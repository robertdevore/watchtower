package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/icholy/digest"
)

const maxRTSPMetadata = 32768

type rtspTrack struct {
	Kind   string   `json:"kind"`
	Codecs []string `json:"codecs"`
}

func rtspDescribeCommand(args []string) error {
	if (len(args) != 2 && len(args) != 3) || args[len(args)-1] != "--confirm" {
		return errors.New("RTSP metadata lookup requires an authorized endpoint and --confirm")
	}
	endpoint, err := url.Parse(args[0])
	if err != nil || !authorizedLocalURL(endpoint, "rtsp", "rtsps") || len(endpoint.String()) > 2048 {
		return errors.New("RTSP metadata requires a private IP endpoint with no embedded credentials or query")
	}
	var login cameraLogin
	if len(args) == 3 {
		login, err = readCameraLogin(args[1])
		if err != nil {
			return err
		}
		if strings.Contains(login.Username, ":") {
			return errors.New("camera usernames cannot contain a colon")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	tracks, err := describeRTSP(ctx, endpoint, login, nil)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"schema": "watchtower.rtsp-description/v1", "tracks": tracks})
}

func describeRTSP(ctx context.Context, endpoint *url.URL, login cameraLogin, tlsConfig *tls.Config) ([]rtspTrack, error) {
	if login.Username != "" && endpoint.Scheme == "rtsp" && (!login.AllowHTTP || login.Auth != "digest") {
		return nil, errors.New("plain RTSP credentials require explicit Digest and allow_http for an isolated camera network")
	}
	port := endpoint.Port()
	if port == "" {
		port = "554"
		if endpoint.Scheme == "rtsps" {
			port = "322"
		}
	}
	address := net.JoinHostPort(endpoint.Hostname(), port)
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	var conn net.Conn
	var err error
	if endpoint.Scheme == "rtsps" {
		if tlsConfig == nil {
			tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConfig}).DialContext(ctx, "tcp", address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return nil, errors.New("could not connect to the authorized RTSP endpoint")
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return nil, errors.New("could not set RTSP metadata deadline")
		}
	}
	reader := bufio.NewReader(io.LimitReader(conn, maxRTSPMetadata+16384))
	uri := endpoint.String()
	authorization := ""
	if login.Username != "" && login.Auth == "basic" {
		authorization = "Basic " + base64.StdEncoding.EncodeToString([]byte(login.Username+":"+login.Password))
	}
	for sequence := 1; sequence <= 2; sequence++ {
		status, headers, body, err := exchangeRTSP(conn, reader, uri, authorization, sequence)
		if err != nil {
			return nil, err
		}
		if status == http.StatusOK {
			mediaType, _, _ := mime.ParseMediaType(headers.Get("Content-Type"))
			if mediaType != "application/sdp" {
				return nil, errors.New("RTSP camera did not return an SDP description")
			}
			return rtspTracks(string(body))
		}
		if status != http.StatusUnauthorized || sequence == 2 || login.Username == "" || login.Auth == "basic" {
			return nil, fmt.Errorf("RTSP metadata request returned status %d", status)
		}
		challenge, err := cameraDigestChallenge(headers)
		if err != nil {
			return nil, errors.New("RTSP camera did not offer supported Digest authentication")
		}
		credential, err := digest.Digest(challenge, digest.Options{
			Method: "DESCRIBE", URI: uri, Count: 1, Username: login.Username, Password: login.Password,
		})
		if err != nil {
			return nil, errors.New("could not create RTSP Digest response")
		}
		authorization = credential.String()
	}
	return nil, errors.New("RTSP authentication failed")
}

func exchangeRTSP(conn net.Conn, reader *bufio.Reader, uri, authorization string, sequence int) (int, http.Header, []byte, error) {
	var request strings.Builder
	fmt.Fprintf(&request, "DESCRIBE %s RTSP/1.0\r\nCSeq: %d\r\nAccept: application/sdp\r\n", uri, sequence)
	if authorization != "" {
		fmt.Fprintf(&request, "Authorization: %s\r\n", authorization)
	}
	request.WriteString("\r\n")
	if _, err := io.WriteString(conn, request.String()); err != nil {
		return 0, nil, nil, errors.New("RTSP metadata request interrupted")
	}
	invalid := errors.New("invalid or incomplete RTSP metadata response")
	line, err := reader.ReadSlice('\n')
	fields := strings.Fields(string(line))
	if err != nil || len(fields) < 2 || fields[0] != "RTSP/1.0" || len(fields[1]) != 3 {
		return 0, nil, nil, invalid
	}
	status, err := strconv.Atoi(fields[1])
	if err != nil || status < 100 || status > 599 {
		return 0, nil, nil, invalid
	}
	headers, err := textproto.NewReader(reader).ReadMIMEHeader()
	if err != nil || len(headers.Values("Cseq")) != 1 || headers.Get("Cseq") != strconv.Itoa(sequence) {
		return 0, nil, nil, invalid
	}
	if status >= 300 && status < 400 {
		return status, nil, nil, nil
	}
	lengths := headers.Values("Content-Length")
	if len(lengths) == 0 && status != http.StatusOK {
		return status, http.Header(headers), nil, nil
	}
	if len(lengths) != 1 {
		return 0, nil, nil, invalid
	}
	length, err := strconv.Atoi(lengths[0])
	if err != nil || length < 0 || length > maxRTSPMetadata {
		return 0, nil, nil, invalid
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(reader, body); err != nil {
		return 0, nil, nil, invalid
	}
	return status, http.Header(headers), body, nil
}

func rtspTracks(document string) ([]rtspTrack, error) {
	var tracks []rtspTrack
	for _, line := range strings.Split(document, "\n") {
		line = strings.TrimSpace(line)
		if media, ok := strings.CutPrefix(line, "m="); ok {
			parts := strings.Fields(media)
			if len(parts) < 4 || len(tracks) == 24 {
				return nil, errors.New("invalid RTSP media description")
			}
			kind := "other"
			switch parts[0] {
			case "audio", "video", "text", "application":
				kind = parts[0]
			}
			tracks = append(tracks, rtspTrack{Kind: kind, Codecs: []string{}})
		}
		if mapping, ok := strings.CutPrefix(line, "a=rtpmap:"); ok && len(tracks) > 0 {
			fields := strings.Fields(mapping)
			if len(fields) != 2 {
				continue
			}
			codec, _, ok := strings.Cut(fields[1], "/")
			track := &tracks[len(tracks)-1]
			if ok && len(codec) > 0 && len(codec) <= 40 && len(track.Codecs) < 16 &&
				strings.IndexFunc(codec, func(r rune) bool {
					return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.')
				}) == -1 {
				track.Codecs = append(track.Codecs, codec)
			}
		}
	}
	if len(tracks) == 0 {
		return nil, errors.New("RTSP description contains no media tracks")
	}
	return tracks, nil
}
