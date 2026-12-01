package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type sourceConfig struct {
	Kind       string `json:"kind"`
	Input      string `json:"input"`
	Credential string `json:"credential"`
	AuthFile   string `json:"auth_file,omitempty"`
}

var errSourceSandbox = errors.New("required FFmpeg source sandbox could not be applied")

func source(path, core string) error {
	document, err := readPrivate(path)
	if err != nil {
		return errors.New("could not open source configuration")
	}
	defer document.Close()
	file, err := document.Stat()
	if err != nil || !file.Mode().IsRegular() || file.Mode().Perm()&0077 != 0 || file.Size() > 4096 {
		return errors.New("source configuration must be a private regular file at most 4096 bytes")
	}
	var config sourceConfig
	parser := json.NewDecoder(io.LimitReader(document, 4097))
	parser.DisallowUnknownFields()
	if err := parser.Decode(&config); err != nil || parser.Decode(new(any)) != io.EOF || !validCredential(config.Credential) {
		return errors.New("source configuration is invalid")
	}
	isHTTP := config.Kind == "snapshot" || config.Kind == "mjpeg"
	var cameraClient *http.Client
	var args []string
	var rtsp rtspSource
	if isHTTP {
		cameraClient, err = cameraHTTPClient(config.Input, config.AuthFile)
	} else if config.Kind == "rtsp" {
		rtsp, err = newRTSPSource(config)
	} else {
		args, err = config.ffmpegArgs()
	}
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(core)
	if err != nil || port < 1000 || port > 65535 {
		return errors.New("invalid core port")
	}
	base := "http://127.0.0.1:" + core + "/v1/device/"
	client := &http.Client{Timeout: 4 * time.Second, CheckRedirect: rejectRedirect, Transport: &http.Transport{}}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	seq, err := initialSequence(ctx, client, base, config.Credential, config.Kind != "file")
	if err != nil {
		return err
	}
	lastAttempt := time.Time{}
	send := func(frame []byte) (bool, error) {
		if wait := time.Until(lastAttempt.Add(400 * time.Millisecond)); wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return false, ctx.Err()
			}
		}
		lastAttempt = time.Now()
		seq++
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"frame", bytes.NewReader(frame))
		if err != nil {
			return false, err
		}
		req.Header.Set("Content-Type", "image/jpeg")
		req.Header.Set("Authorization", "Bearer "+config.Credential)
		req.Header.Set("X-Watchtower-Sequence", strconv.FormatInt(seq, 10))
		capturedAt := time.Now().UnixMilli()
		req.Header.Set("X-Watchtower-Captured-At", strconv.FormatInt(capturedAt, 10))
		res, err := client.Do(req)
		if err != nil {
			reply, statusErr := readSourceStatus(ctx, client, base, config.Credential)
			if statusErr == nil && reply.confirmed(seq, capturedAt) {
				return true, nil
			}
			if errors.Is(statusErr, errDeviceUnavailable) {
				return false, statusErr
			}
			return false, errors.New("core connection interrupted")
		}
		defer res.Body.Close()
		io.Copy(io.Discard, io.LimitReader(res.Body, 8192))
		switch res.StatusCode {
		case http.StatusCreated:
			return true, nil
		case http.StatusTooManyRequests:
			return false, nil
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict:
			return false, errDeviceUnavailable
		default:
			return false, fmt.Errorf("core rejected a frame with HTTP %d", res.StatusCode)
		}
	}

	delay := time.Second
	var delivered int
	for ctx.Err() == nil {
		var received int
		switch config.Kind {
		case "snapshot":
			err = pullSnapshot(ctx, cameraClient, config.Input, send)
		case "mjpeg":
			received, err = pullHTTPStream(ctx, cameraClient, config.Input, send)
		case "rtsp":
			received, err = rtsp.pull(ctx, send)
		default:
			received, err = pullMJPEGInput(ctx, args, nil, config.Kind, config.Input, send)
		}
		delivered += received
		if ctx.Err() != nil {
			break
		}
		if errors.Is(err, errDeviceUnavailable) || errors.Is(err, errSourceSandbox) {
			return err
		}
		if config.Kind == "file" {
			if err != nil {
				return err
			}
			if delivered == 0 {
				return errors.New("source produced no usable frames")
			}
			return nil
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
		}
		if err == nil || received > 0 {
			delay = time.Second
		} else if delay < 8*time.Second {
			delay *= 2
		}
	}
	return nil
}

var errDeviceUnavailable = errors.New("camera credential revoked, disabled or reused")
var errSourceCoreUnavailable = errors.New("could not connect to the Watchtower core")

func validCredential(value string) bool { return validEncodedID(value, 43) }

func validEncodedID(value string, size int) bool {
	if len(value) != size {
		return false
	}
	return strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	}) == -1
}

func rejectRedirect(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

type sourceStatus struct {
	State      string
	Sequence   int64
	LastUpload *struct {
		ID         string
		Sequence   int64
		CapturedAt int64 `json:"captured_at"`
	} `json:"last_upload"`
}

func (status sourceStatus) confirmed(sequence, capturedAt int64) bool {
	receipt := status.LastUpload
	return status.Sequence == sequence && receipt != nil && receipt.ID != "" &&
		receipt.Sequence == sequence && receipt.CapturedAt == capturedAt
}

func initialSequence(ctx context.Context, client *http.Client, base, credential string, retry bool) (int64, error) {
	delay := time.Second
	for {
		reply, err := readSourceStatus(ctx, client, base, credential)
		if !retry || !errors.Is(err, errSourceCoreUnavailable) {
			return reply.Sequence, err
		}
		fmt.Fprintln(os.Stderr, err)
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(delay):
		}
		if delay < 8*time.Second {
			delay *= 2
		}
	}
}

func readSourceStatus(ctx context.Context, client *http.Client, base, credential string) (sourceStatus, error) {
	var reply sourceStatus
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"status", strings.NewReader("{}"))
	if err != nil {
		return reply, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+credential)
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return reply, ctx.Err()
		}
		return reply, errSourceCoreUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
		return reply, errDeviceUnavailable
	}
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
		return reply, errSourceCoreUnavailable
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&reply) != nil {
		return reply, errors.New("could not read Watchtower camera status")
	}
	if reply.State != "active" {
		return reply, errDeviceUnavailable
	}
	return reply, nil
}

func authorizedLocalURL(uri *url.URL, schemes ...string) bool {
	address, err := netip.ParseAddr(uri.Hostname())
	if err != nil || !(address.IsPrivate() || address.IsLoopback()) || uri.User != nil || uri.ForceQuery || uri.RawQuery != "" || uri.Fragment != "" {
		return false
	}
	if port := uri.Port(); port != "" {
		value, err := strconv.ParseUint(port, 10, 16)
		if err != nil || value == 0 {
			return false
		}
	}
	for _, scheme := range schemes {
		if uri.Scheme == scheme {
			return true
		}
	}
	return false
}

func (config sourceConfig) ffmpegArgs() ([]string, error) {
	if config.AuthFile != "" {
		return nil, errors.New("camera credential files are currently supported for HTTPS snapshots and MJPEG")
	}
	prelude := []string{"-hide_banner", "-nostdin", "-loglevel", "error"}
	switch config.Kind {
	case "file":
		stat, err := os.Stat(config.Input)
		if err != nil || !stat.Mode().IsRegular() || !strings.HasPrefix(config.Input, "/") {
			return nil, errors.New("file adapter requires an absolute path to a regular media file")
		}
		prelude = append(prelude, "-re", "-protocol_whitelist", "file,pipe", "-format_whitelist", "mov,matroska,avi,mjpeg,mpegts")
	case "avfoundation":
		camera, err := strconv.Atoi(config.Input)
		if err != nil || camera < 0 || camera > 99 {
			return nil, errors.New("AVFoundation adapter requires a numbered local device")
		}
		prelude = append(prelude, "-f", "avfoundation", "-framerate", "30", "-video_size", "640x480")
		config.Input = strconv.Itoa(camera) + ":none"
	case "v4l2":
		prefix := "/dev/video"
		device, err := strconv.Atoi(strings.TrimPrefix(config.Input, prefix))
		if !strings.HasPrefix(config.Input, prefix) || err != nil || device < 0 || device > 99 {
			return nil, errors.New("Video4Linux adapter requires /dev/video followed by an index")
		}
		prelude = append(prelude, "-f", "v4l2", "-framerate", "15", "-video_size", "640x480")
	default:
		return nil, errors.New("source type must be file, snapshot, mjpeg, rtsp, avfoundation or v4l2")
	}
	return jpegOutputArgs(append(prelude, "-i", config.Input)), nil
}

func jpegOutputArgs(args []string) []string {
	return append(args, "-map", "0:v:0", "-an", "-sn", "-dn", "-vf",
		"fps=2,scale=w=640:h=480:force_original_aspect_ratio=decrease:force_divisible_by=2",
		"-threads", "1", "-c:v", "mjpeg", "-q:v", "5", "-flush_packets", "1", "-f", "mpjpeg", "pipe:1")
}

func pullSnapshot(ctx context.Context, client *http.Client, address string, send func([]byte) (bool, error)) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return errors.New("invalid snapshot address")
	}
	reply, err := client.Do(request)
	if err != nil {
		return errors.New("snapshot connection interrupted")
	}
	defer reply.Body.Close()
	if reply.StatusCode != http.StatusOK {
		return fmt.Errorf("snapshot camera returned HTTP %d", reply.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(reply.Body, maxFrame+1))
	if err != nil || len(data) > maxFrame {
		return errors.New("snapshot exceeded the frame size limit")
	}
	_, err = send(data)
	return err
}

func pullHTTPStream(ctx context.Context, client *http.Client, address string, send func([]byte) (bool, error)) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	timer := time.AfterFunc(12*time.Second, cancel)
	defer timer.Stop()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, errors.New("invalid MJPEG address")
	}
	reply, err := client.Do(request)
	if err != nil {
		return 0, errors.New("MJPEG connection interrupted")
	}
	defer reply.Body.Close()
	contentType, parameters, err := mime.ParseMediaType(reply.Header.Get("Content-Type"))
	boundary := parameters["boundary"]
	if err != nil || reply.StatusCode != http.StatusOK || contentType != "multipart/x-mixed-replace" || len(boundary) < 1 || len(boundary) > 70 {
		return 0, errors.New("MJPEG camera did not return a supported multipart response")
	}
	return forwardMultipart(multipart.NewReader(reply.Body, boundary), timer, send)
}

func forwardMultipart(reader *multipart.Reader, timer *time.Timer, send func([]byte) (bool, error)) (int, error) {
	delivered := 0
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return delivered, nil
		}
		if err != nil {
			return delivered, errors.New("multipart camera stream was interrupted")
		}
		jpg, err := io.ReadAll(io.LimitReader(part, maxFrame+1))
		if err != nil || len(jpg) > maxFrame {
			return delivered, errors.New("adapter frame exceeded its size limit")
		}
		timer.Reset(12 * time.Second)
		accepted, err := send(jpg)
		if err != nil {
			return delivered, err
		}
		if accepted {
			delivered++
		}
	}
}

func pullMJPEGInput(ctx context.Context, args []string, input io.Reader, profile, source string, send func([]byte) (bool, error)) (int, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	child := exec.CommandContext(ctx, "ffmpeg", args...)
	child.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C"}
	sandbox := os.Getenv("WATCHTOWER_SOURCE_SANDBOX")
	switch sandbox {
	case "":
	case "required":
		var err error
		child, err = confinedFFmpegCommand(ctx, child, profile, source)
		if err != nil {
			return 0, fmt.Errorf("%w: %s", errSourceSandbox, err)
		}
	default:
		return 0, fmt.Errorf("%w: WATCHTOWER_SOURCE_SANDBOX must be unset or required", errSourceSandbox)
	}
	child.Stdin = input
	// FFmpeg diagnostics may include the source URL.
	child.Stderr = io.Discard
	stream, err := child.StdoutPipe()
	if err != nil || child.Start() != nil {
		return 0, errors.New("could not start FFmpeg")
	}
	// An idle source must not leave a capture process alive indefinitely.
	timer := time.AfterFunc(12*time.Second, cancel)
	defer timer.Stop()
	// The FFmpeg multipart muxer terminates its stream at EOF without writing
	// the terminal closing delimiter. Use its exit status as the final verdict.
	delivered, feedError := forwardMultipart(multipart.NewReader(stream, "ffmpeg"), timer, send)
	if feedError != nil && feedError.Error() == "multipart camera stream was interrupted" && delivered > 0 {
		feedError = nil
	}
	if feedError != nil {
		cancel()
		child.Wait()
		return delivered, feedError
	}
	if err := child.Wait(); err != nil {
		var exit *exec.ExitError
		if sandbox == "required" && errors.As(err, &exit) && exit.ExitCode() == ffmpegSandboxFailure {
			return delivered, errSourceSandbox
		}
		return delivered, errors.New("FFmpeg input disconnected or could not be decoded")
	}
	return delivered, nil
}
