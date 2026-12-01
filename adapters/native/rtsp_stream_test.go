package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"image/jpeg"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bluenviron/gortsplib/v4"
	"github.com/bluenviron/gortsplib/v4/pkg/base"
	"github.com/bluenviron/gortsplib/v4/pkg/description"
	"github.com/bluenviron/gortsplib/v4/pkg/format"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/icholy/digest"
)

func TestRTSPRecordingRelayDecodesVideo(t *testing.T) {
	for _, mode := range []string{"anonymous", "digest", "basic_tls"} {
		t.Run(mode, func(t *testing.T) { checkRTSPRecording(t, mode, false) })
	}
}

func TestRTSPSStationRecording(t *testing.T) {
	if os.Getenv("WATCHTOWER_RTSPS_STATION_TEST") != "1" {
		t.Skip("enable with WATCHTOWER_RTSPS_STATION_TEST=1 after building the station")
	}
	checkRTSPRecording(t, "basic_tls", true)
}

func checkRTSPRecording(t *testing.T, mode string, station bool) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg is unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-f", "lavfi",
		"-i", "color=blue:s=160x120", "-frames:v", "1", "-c:v", "libx264",
		"-tune", "zerolatency", "-f", "h264", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	var frame h264.AnnexB
	if err := frame.Unmarshal(raw); err != nil {
		t.Fatal(err)
	}
	codec := &format.H264{PayloadTyp: 96, PacketizationMode: 1}
	for _, nalu := range frame {
		switch nalu[0] & 0x1f {
		case 7:
			codec.SPS = nalu
		case 8:
			codec.PPS = nalu
		}
	}
	cameraVideo := &description.Media{Type: description.MediaTypeVideo, Formats: []format.Format{codec}}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	camera := &rtspTestCamera{rtspRelay: rtspRelay{path: "/camera"}, mode: mode}
	camera.server = &gortsplib.Server{
		Handler: camera, RTSPAddress: listener.Addr().String(),
		Listen: func(_, _ string) (net.Listener, error) { return listener, nil },
	}
	scheme := "rtsp"
	login := cameraLogin{Username: "fixture", Password: "secret", Auth: "digest", AllowHTTP: true}
	if mode == "basic_tls" {
		tlsFixture := httptest.NewTLSServer(nil)
		camera.server.TLSConfig = &tls.Config{Certificates: tlsFixture.TLS.Certificates, MinVersion: tls.VersionTLS12}
		login.Auth = "basic"
		login.AllowHTTP = false
		login.CAPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsFixture.Certificate().Raw}))
		tlsFixture.Close()
		scheme = "rtsps"
	}
	camera.stream = &gortsplib.ServerStream{
		Server: camera.server, Desc: &description.Session{Medias: []*description.Media{cameraVideo}},
	}
	if err := camera.server.Start(); err != nil {
		listener.Close()
		t.Fatal(err)
	}
	if err := camera.stream.Initialize(); err != nil {
		camera.server.Close()
		t.Fatal(err)
	}
	defer camera.Close()
	config := sourceConfig{Input: scheme + "://" + listener.Addr().String() + camera.path}
	if mode != "anonymous" {
		config.AuthFile = filepath.Join(t.TempDir(), "login.json")
		document, err := json.Marshal(login)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(config.AuthFile, document, 0600); err != nil {
			t.Fatal(err)
		}
	}
	encoder, err := codec.CreateEncoder()
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 1)
	defer func() {
		cancel()
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}()
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		var stamp uint32
		for {
			select {
			case <-ctx.Done():
				errs <- nil
				return
			case <-ticker.C:
				packets, err := encoder.Encode(frame)
				if err != nil {
					errs <- err
					return
				}
				stamp += 9000
				for _, packet := range packets {
					packet.Timestamp = stamp
					if err := camera.stream.WritePacketRTP(cameraVideo, packet); err != nil {
						errs <- err
						return
					}
				}
			}
		}
	}()
	if mode == "basic_tls" {
		untrusted, err := newRTSPSource(sourceConfig{Input: config.Input})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := untrusted.pull(ctx, nil); err == nil || !strings.Contains(err.Error(), "description was refused") {
			t.Fatalf("unexpected behavior with an untrusted camera certificate: %v", err)
		}
	}
	if station {
		checkRTSPStation(t, ctx, config)
		return
	}
	source, err := newRTSPSource(config)
	if err != nil {
		t.Fatal(err)
	}
	reached := errors.New("decoded RTSP video")
	_, err = source.pull(ctx, func(data []byte) (bool, error) {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width < 160 || cfg.Height < 120 {
			return false, errors.New("invalid frame from RTSP relay")
		}
		return false, reached
	})
	if !errors.Is(err, reached) {
		t.Fatalf("stream did not decode: %v", err)
	}
}

type rtspTestCamera struct {
	rtspRelay
	mode string
}

func (s *rtspTestCamera) denied(req *base.Request) *base.Response {
	if s.mode == "anonymous" {
		return nil
	}
	if s.mode == "basic_tls" {
		if strings.Join(req.Header["Authorization"], " ") == "Basic Zml4dHVyZTpzZWNyZXQ=" {
			return nil
		}
		return &base.Response{StatusCode: base.StatusUnauthorized, Header: base.Header{
			"WWW-Authenticate": base.HeaderValue{`Basic realm="camera"`},
		}}
	}
	wantedURI := req.URL.CloneWithoutCredentials().String()
	details, err := digest.ParseCredentials(strings.Join(req.Header["Authorization"], " "))
	if err == nil {
		hash := func(v string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(v))) }
		want := hash(hash("fixture:camera:secret") + ":camera-nonce:" + fmt.Sprintf("%08x", details.Nc) +
			":" + details.Cnonce + ":auth:" + hash(string(req.Method)+":"+wantedURI))
		if details.URI == wantedURI && details.Algorithm == "SHA-256" && details.Response == want {
			return nil
		}
	}
	return &base.Response{StatusCode: base.StatusUnauthorized, Header: base.Header{
		"WWW-Authenticate": base.HeaderValue{`Basic realm="camera"`, `Digest realm="camera",nonce="camera-nonce",algorithm=SHA-256,qop="auth"`},
	}}
}

func (s *rtspTestCamera) OnDescribe(ctx *gortsplib.ServerHandlerOnDescribeCtx) (*base.Response, *gortsplib.ServerStream, error) {
	if response := s.denied(ctx.Request); response != nil {
		return response, nil, nil
	}
	return s.rtspRelay.OnDescribe(ctx)
}

func (s *rtspTestCamera) OnSetup(ctx *gortsplib.ServerHandlerOnSetupCtx) (*base.Response, *gortsplib.ServerStream, error) {
	if response := s.denied(ctx.Request); response != nil {
		return response, nil, nil
	}
	return s.rtspRelay.OnSetup(ctx)
}

type rtspDescriptionRedirect struct {
	destination string
	requests    atomic.Int32
}

func (r *rtspDescriptionRedirect) OnDescribe(*gortsplib.ServerHandlerOnDescribeCtx) (*base.Response, *gortsplib.ServerStream, error) {
	r.requests.Add(1)
	return &base.Response{StatusCode: base.StatusFound, Header: base.Header{
		"Location": base.HeaderValue{r.destination},
	}}, nil, nil
}

func TestRTSPRecordingRefusesRedirect(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	handler := &rtspDescriptionRedirect{destination: "rtsp://" + listener.Addr().String() + "/other"}
	camera := &gortsplib.Server{RTSPAddress: listener.Addr().String(), Handler: handler,
		Listen: func(_, _ string) (net.Listener, error) { return listener, nil }}
	if err := camera.Start(); err != nil {
		listener.Close()
		t.Fatal(err)
	}
	defer camera.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	endpoint := &url.URL{Scheme: "rtsp", Host: listener.Addr().String(), Path: "/camera"}
	_, err = (rtspSource{endpoint: endpoint}).pull(ctx, nil)
	if err == nil || !strings.Contains(err.Error(), "description was refused") || handler.requests.Load() != 1 {
		t.Fatalf("unexpected redirect handling: %v (%d descriptions)", err, handler.requests.Load())
	}
}
