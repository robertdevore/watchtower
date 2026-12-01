package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bluenviron/gortsplib/v4"
	"github.com/bluenviron/gortsplib/v4/pkg/base"
	"github.com/bluenviron/gortsplib/v4/pkg/description"
	"github.com/bluenviron/gortsplib/v4/pkg/format"
	"github.com/icholy/digest"
	"github.com/pion/rtp"
)

type rtspSource struct {
	endpoint *url.URL
	login    cameraLogin
	tls      *tls.Config
}

func newRTSPSource(config sourceConfig) (rtspSource, error) {
	endpoint, err := url.Parse(config.Input)
	if err != nil || !authorizedLocalURL(endpoint, "rtsp", "rtsps") || len(endpoint.String()) > 2048 {
		return rtspSource{}, errors.New("RTSP requires a private IP endpoint with no embedded credentials or query")
	}
	source := rtspSource{endpoint: endpoint}
	if config.AuthFile != "" {
		source.login, err = readCameraLogin(config.AuthFile)
		if err != nil {
			return rtspSource{}, err
		}
		if strings.Contains(source.login.Username, ":") {
			return rtspSource{}, errors.New("camera usernames cannot contain a colon")
		}
		if endpoint.Scheme == "rtsp" && (!source.login.AllowHTTP || source.login.Auth != "digest") {
			return rtspSource{}, errors.New("plain RTSP credentials require explicit Digest and allow_http for an isolated camera network")
		}
	}
	source.tls, err = cameraTLSConfig(endpoint, source.login.CAPEM)
	return source, err
}

func rtspAddress(endpoint *url.URL) string {
	port := endpoint.Port()
	if port == "" {
		port = "554"
		if endpoint.Scheme == "rtsps" {
			port = "322"
		}
	}
	return net.JoinHostPort(endpoint.Hostname(), port)
}

func (s rtspSource) matches(endpoint *base.URL) bool {
	return endpoint != nil && endpoint.Scheme == s.endpoint.Scheme && rtspAddress((*url.URL)(endpoint)) == rtspAddress(s.endpoint)
}

func (s rtspSource) pull(ctx context.Context, send func([]byte) (bool, error)) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	transport := gortsplib.TransportTCP
	address := rtspAddress(s.endpoint)
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	client := &gortsplib.Client{
		Scheme: s.endpoint.Scheme, Host: s.endpoint.Host,
		ReadTimeout: 4 * time.Second, WriteTimeout: 4 * time.Second, Transport: &transport,
		TLSConfig: s.tls,
		DialContext: func(ctx context.Context, network, destination string) (net.Conn, error) {
			if network != "tcp" || destination != address {
				return nil, errors.New("RTSP dial left its approved endpoint")
			}
			return dialer.DialContext(ctx, network, address)
		},
	}
	endpoint := base.URL(*s.endpoint)
	if s.login.Username != "" {
		endpoint.User = url.UserPassword(s.login.Username, s.login.Password)
	}
	var challenge *digest.Challenge
	nonceCount := 0
	client.OnResponse = func(response *base.Response) {
		if response.StatusCode >= 300 && response.StatusCode < 400 {
			delete(response.Header, "Location")
		}
		if response.StatusCode != base.StatusUnauthorized || s.login.Username == "" {
			return
		}
		offers := response.Header["WWW-Authenticate"]
		if s.login.Auth == "basic" {
			for _, offer := range offers {
				if strings.HasPrefix(strings.ToLower(offer), "basic ") {
					response.Header["WWW-Authenticate"] = base.HeaderValue{offer}
					return
				}
			}
		} else {
			headers := http.Header{}
			for _, offer := range offers {
				parsed, err := digest.ParseChallenge(offer)
				if err == nil && (parsed.Algorithm == "" || strings.EqualFold(parsed.Algorithm, "MD5") ||
					strings.EqualFold(parsed.Algorithm, "SHA-256")) {
					headers.Add("WWW-Authenticate", offer)
				}
			}
			selected, err := cameraDigestChallenge(headers)
			if err == nil {
				if challenge == nil || selected.Nonce != challenge.Nonce {
					nonceCount = 0
				}
				challenge = selected
				response.Header["WWW-Authenticate"] = base.HeaderValue{selected.String()}
				return
			}
			challenge = nil
		}
		delete(response.Header, "WWW-Authenticate")
	}
	client.OnRequest = func(request *base.Request) {
		if s.login.Auth == "basic" && s.matches(request.URL) {
			return
		}
		delete(request.Header, "Authorization")
		if challenge == nil || !s.matches(request.URL) {
			return
		}
		nonceCount++
		authorization, err := digest.Digest(challenge, digest.Options{
			Method: string(request.Method), URI: request.URL.CloneWithoutCredentials().String(),
			Count: nonceCount, Username: s.login.Username, Password: s.login.Password,
		})
		if err == nil {
			request.Header["Authorization"] = base.HeaderValue{authorization.String()}
		}
	}
	if err := client.Start2(); err != nil {
		return 0, errors.New("could not initialize the authorized RTSP connection")
	}
	defer client.Close()
	stop := context.AfterFunc(ctx, client.Close)
	defer stop()

	stream, _, err := client.Describe(&endpoint)
	if err != nil || !s.matches(stream.BaseURL) {
		return 0, errors.New("RTSP camera description was refused or left its approved endpoint")
	}
	var upstreamVideo *description.Media
	for _, media := range stream.Medias {
		if media.Type == description.MediaTypeVideo && !media.IsBackChannel {
			upstreamVideo = media
			break
		}
	}
	if upstreamVideo == nil {
		return 0, errors.New("RTSP camera did not describe a video track")
	}
	if advertised, err := url.Parse(upstreamVideo.Control); err != nil ||
		(advertised.Host != "" && !s.matches((*base.URL)(advertised))) {
		return 0, errors.New("RTSP track control left its approved endpoint")
	}
	control, err := upstreamVideo.URL(stream.BaseURL)
	if err != nil || !s.matches(control) {
		return 0, errors.New("RTSP track control left its approved endpoint")
	}
	if _, err := client.Setup(stream.BaseURL, upstreamVideo, 0, 0); err != nil {
		return 0, errors.New("RTSP camera refused TCP video setup")
	}

	video := &description.Media{Type: description.MediaTypeVideo, Formats: upstreamVideo.Formats}
	relay, remote, err := newRTSPRelay(video)
	if err != nil {
		return 0, err
	}
	defer func() {
		client.Close()
		relay.Close()
	}()
	client.OnPacketRTPAny(func(_ *description.Media, _ format.Format, packet *rtp.Packet) {
		_ = relay.stream.WritePacketRTP(video, packet)
	})
	if _, err := client.Play(nil); err != nil {
		return 0, errors.New("RTSP camera refused playback")
	}
	go func() {
		_ = client.Wait()
		cancel()
	}()
	// The unguessable relay path is delivered on stdin instead of the process list.
	playlist := "ffconcat version 1.0\nfile " + remote + "\noption rtsp_transport tcp\noption timeout 4000000\n"
	args := jpegOutputArgs([]string{"-hide_banner", "-nostdin", "-loglevel", "error",
		"-f", "concat", "-safe", "0", "-protocol_whitelist", "pipe,rtsp,tcp", "-format_whitelist", "concat,rtsp", "-i", "pipe:0"})
	return pullMJPEGInput(ctx, args, strings.NewReader(playlist), "rtsp", strconv.Itoa(relay.port), send)
}

type rtspRelay struct {
	server *gortsplib.Server
	stream *gortsplib.ServerStream
	path   string
	port   int
}

func newRTSPRelay(video *description.Media) (*rtspRelay, string, error) {
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, "", errors.New("could not authorize the RTSP decoder relay")
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, "", errors.New("could not bind the RTSP decoder relay")
	}
	relay := &rtspRelay{path: "/" + base64.RawURLEncoding.EncodeToString(nonce[:]), port: listener.Addr().(*net.TCPAddr).Port}
	relay.server = &gortsplib.Server{
		RTSPAddress: listener.Addr().String(), Handler: relay,
		ReadTimeout: 4 * time.Second, WriteTimeout: 4 * time.Second,
		Listen: func(_, _ string) (net.Listener, error) { return listener, nil },
	}
	relay.stream = &gortsplib.ServerStream{Server: relay.server, Desc: &description.Session{Medias: []*description.Media{video}}}
	if err := relay.server.Start(); err != nil {
		listener.Close()
		return nil, "", errors.New("could not start the RTSP decoder relay")
	}
	if err := relay.stream.Initialize(); err != nil {
		relay.server.Close()
		return nil, "", errors.New("could not set up the RTSP decoder relay")
	}
	return relay, "rtsp://" + listener.Addr().String() + relay.path, nil
}

func (r *rtspRelay) Close() {
	r.stream.Close()
	r.server.Close()
}

func (r *rtspRelay) accept(path string) (*base.Response, *gortsplib.ServerStream, error) {
	if path != r.path {
		return &base.Response{StatusCode: base.StatusNotFound}, nil, nil
	}
	return &base.Response{StatusCode: base.StatusOK}, r.stream, nil
}

func (r *rtspRelay) OnDescribe(ctx *gortsplib.ServerHandlerOnDescribeCtx) (*base.Response, *gortsplib.ServerStream, error) {
	return r.accept(ctx.Path)
}

func (r *rtspRelay) OnSetup(ctx *gortsplib.ServerHandlerOnSetupCtx) (*base.Response, *gortsplib.ServerStream, error) {
	return r.accept(ctx.Path)
}

func (*rtspRelay) OnPlay(*gortsplib.ServerHandlerOnPlayCtx) (*base.Response, error) {
	return &base.Response{StatusCode: base.StatusOK}, nil
}
