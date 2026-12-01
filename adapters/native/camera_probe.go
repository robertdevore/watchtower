package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

type cameraTransport struct {
	origin string
	login  cameraLogin
	base   *http.Transport
}

func (t cameraTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme+"://"+req.URL.Host != t.origin {
		return nil, errors.New("camera request left its approved origin")
	}
	copy := req.Clone(req.Context())
	copy.SetBasicAuth(t.login.Username, t.login.Password)
	return t.base.RoundTrip(copy)
}

func cameraHTTPClient(address, authFile string) (*http.Client, error) {
	endpoint, err := url.Parse(address)
	if err != nil || !authorizedLocalURL(endpoint, "http", "https") {
		return nil, errors.New("use an authorized HTTP or HTTPS camera URL with a private IP and no embedded credentials")
	}
	transport := &http.Transport{ResponseHeaderTimeout: 4 * time.Second, DisableCompression: true}
	var selected http.RoundTripper = transport
	if authFile != "" {
		if endpoint.Scheme != "https" {
			return nil, errors.New("HTTP camera credentials require HTTPS with normal certificate validation")
		}
		login, err := readCameraLogin(authFile)
		if err != nil {
			return nil, err
		}
		if strings.Contains(login.Username, ":") {
			return nil, errors.New("HTTPS camera usernames cannot contain a colon")
		}
		transport.TLSClientConfig, err = cameraTLSConfig(endpoint, login.CAPEM)
		if err != nil {
			return nil, err
		}
		if login.Auth == "digest" {
			selected = newCameraDigestTransport(endpoint, login, transport)
		} else {
			selected = cameraTransport{endpoint.Scheme + "://" + endpoint.Host, login, transport}
		}
	}
	return &http.Client{CheckRedirect: rejectRedirect, Transport: selected}, nil
}

var errProbeFrame = errors.New("connection probe finished")
var errProbeDecode = errors.New("camera returned an unsupported JPEG")

func cameraProbeCommand(args []string) error {
	if len(args) < 3 || len(args) > 4 || args[len(args)-1] != "--confirm" {
		return errors.New("connection testing requires a source type, authorized input and --confirm")
	}
	config := sourceConfig{Kind: args[0], Input: args[1]}
	if len(args) == 4 {
		config.AuthFile = args[2]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	start := time.Now()
	var width, height int
	inspect := func(frame []byte) (bool, error) {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(frame))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1920 ||
			cfg.Height > 1920 || cfg.Width*cfg.Height > 1920*1080 {
			return false, errProbeDecode
		}
		if _, err := jpeg.Decode(bytes.NewReader(frame)); err != nil {
			return false, errProbeDecode
		}
		width, height = cfg.Width, cfg.Height
		return false, errProbeFrame
	}
	var err error
	if config.Kind == "snapshot" || config.Kind == "mjpeg" {
		client, clientErr := cameraHTTPClient(config.Input, config.AuthFile)
		if clientErr != nil {
			return clientErr
		}
		if config.Kind == "snapshot" {
			err = pullSnapshot(ctx, client, config.Input, inspect)
		} else {
			_, err = pullHTTPStream(ctx, client, config.Input, inspect)
		}
	} else if config.Kind == "rtsp" {
		rtsp, prepareErr := newRTSPSource(config)
		if prepareErr != nil {
			return prepareErr
		}
		_, err = rtsp.pull(ctx, inspect)
	} else {
		args, prepareErr := config.ffmpegArgs()
		if prepareErr != nil {
			return prepareErr
		}
		_, err = pullMJPEGInput(ctx, args, nil, config.Kind, config.Input, inspect)
	}
	if !errors.Is(err, errProbeFrame) {
		if err == nil || ctx.Err() != nil {
			return errors.New("camera returned no decodable frame within the probe window")
		}
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"kind": config.Kind, "decoded": true, "width": width, "height": height,
		"output_codec": "jpeg", "elapsed_ms": time.Since(start).Milliseconds(),
	})
}

func cameraAdapters() error {
	_, ffmpeg := exec.LookPath("ffmpeg")
	items := []map[string]any{}
	add := func(kind, input, authorization string, available, snapshot, stream bool) {
		items = append(items, map[string]any{
			"kind": kind, "input": input, "authorization": authorization, "runtime_available": available,
			"snapshot": snapshot, "stream": stream, "audio": false, "camera_controls": []string{},
			"station_codec": "jpeg", "max_frame_bytes": maxFrame, "max_axis_pixels": 1920, "max_image_pixels": 1920 * 1080,
		})
	}
	add("android", "Watchtower Camera", "approved station credential and TLS pin", true, false, true)
	add("snapshot", "literal private HTTP(S) URL", "optional HTTPS Basic or Digest and station credential", true, true, false)
	add("mjpeg", "literal private HTTP(S) URL", "optional HTTPS Basic or Digest and station credential", true, false, true)
	add("rtsp", "literal private RTSP(S) URL", "station credential, optional Digest or RTSPS Basic", ffmpeg == nil, false, true)
	add("file", "absolute local file", "explicit file selection and station credential", ffmpeg == nil, false, true)
	add("avfoundation", "numbered local video device", "local camera permission and station credential", ffmpeg == nil && runtime.GOOS == "darwin", false, true)
	add("v4l2", "/dev/videoN", "local device permissions and station credential", ffmpeg == nil && runtime.GOOS == "linux", false, true)
	return json.NewEncoder(os.Stdout).Encode(items)
}
