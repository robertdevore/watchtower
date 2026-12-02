package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"time"
)

const maxFrame = 1 << 20
const gridWidth = 16
const gridHeight = 12

type rectangle [4]int

type normalizedFrame struct {
	JPEG   []byte `json:"jpeg"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Grid   []int  `json:"grid"`
}

func normalize(input io.Reader, masks []maskRegion, rotation int) error {
	data, err := io.ReadAll(io.LimitReader(input, maxFrame+1))
	if err != nil || len(data) > maxFrame {
		return errors.New("invalid frame length")
	}
	result, err := normalizeFrame(data, masks, rotation)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func normalizeFrame(data []byte, masks []maskRegion, rotation int) (normalizedFrame, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < gridWidth || cfg.Height < gridHeight || cfg.Width > 1920 || cfg.Height > 1920 || cfg.Width*cfg.Height > 1920*1080 {
		return normalizedFrame{}, errors.New("unsupported JPEG size")
	}
	original, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return normalizedFrame{}, errors.New("invalid JPEG")
	}
	frame, err := upright(original, rotation)
	if err != nil {
		return normalizedFrame{}, err
	}
	cfg.Width, cfg.Height = frame.Bounds().Dx(), frame.Bounds().Dy()
	applyMasks(frame, masks)
	grid := make([]int, 0, gridWidth*gridHeight)
	for row := 0; row < gridHeight; row++ {
		for col := 0; col < gridWidth; col++ {
			x1, x2 := col*cfg.Width/gridWidth, (col+1)*cfg.Width/gridWidth
			y1, y2 := row*cfg.Height/gridHeight, (row+1)*cfg.Height/gridHeight
			sum := 0
			for y := y1; y < y2; y += 3 {
				for x := x1; x < x2; x += 3 {
					sum += int(color.GrayModel.Convert(frame.RGBAAt(x, y)).(color.Gray).Y)
				}
			}
			grid = append(grid, sum/(((x2-x1+2)/3)*((y2-y1+2)/3)))
		}
	}
	var output bytes.Buffer
	if err := jpeg.Encode(&output, frame, &jpeg.Options{Quality: 78}); err != nil || output.Len() > maxFrame {
		return normalizedFrame{}, errors.New("normalized frame exceeds limit")
	}
	return normalizedFrame{JPEG: output.Bytes(), Width: cfg.Width, Height: cfg.Height, Grid: grid}, nil
}

func upright(original image.Image, rotation int) (*image.RGBA, error) {
	bounds := original.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if rotation == 0 {
		frame := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(frame, frame.Bounds(), original, bounds.Min, draw.Src)
		return frame, nil
	}
	if rotation != 90 && rotation != 180 && rotation != 270 {
		return nil, errors.New("unsupported rotation")
	}
	targetWidth, targetHeight := width, height
	if rotation != 180 {
		targetWidth, targetHeight = height, width
	}
	if targetWidth < gridWidth || targetHeight < gridHeight {
		return nil, errors.New("unsupported rotated JPEG size")
	}
	frame := image.NewRGBA(image.Rect(0, 0, targetWidth, targetHeight))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			pixel := original.At(bounds.Min.X+x, bounds.Min.Y+y)
			switch rotation {
			case 90:
				frame.Set(height-1-y, x, pixel)
			case 180:
				frame.Set(width-1-x, height-1-y, pixel)
			case 270:
				frame.Set(y, width-1-x, pixel)
			}
		}
	}
	return frame, nil
}

var deviceRoutes = map[string]int64{
	"/v1/device/claim":  4096,
	"/v1/device/status": 4096,
	"/v1/device/frame":  maxFrame,
}

func gateway(bind, upstream, cert, key string) error {
	host, _, err := net.SplitHostPort(bind)
	if err != nil {
		return errors.New("gateway requires an explicit interface IP and port")
	}
	address, err := netip.ParseAddr(host)
	if err != nil || !(address.IsPrivate() || address.IsLoopback()) {
		return errors.New("gateway requires a private or loopback interface IP")
	}
	target, err := url.Parse("http://" + upstream)
	if err != nil || target.Hostname() != "127.0.0.1" || target.Port() == "" {
		return errors.New("gateway upstream must be IPv4 loopback")
	}
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
		ResponseHeaderTimeout: 6 * time.Second,
		MaxConnsPerHost:       8,
	}
	capture, err := newCaptureWorker(target, transport)
	if err != nil {
		return err
	}
	counters := &gatewayCounters{slots: make(chan struct{}, 8)}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			request.Out.Host = target.Host
		},
		Transport: transport,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			counters.upstream.Add(1)
			http.Error(w, "Camera service unavailable", http.StatusBadGateway)
		},
	}
	server := &http.Server{
		Addr:              bind,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 7 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit, exists := deviceRoutes[r.URL.Path]
			if !exists || r.Method != http.MethodPost || r.URL.RawPath != "" || r.URL.RawQuery != "" {
				http.NotFound(w, r)
				return
			}
			if r.ContentLength < 0 || r.ContentLength > limit {
				http.Error(w, "Invalid camera request length", http.StatusRequestEntityTooLarge)
				return
			}
			select {
			case counters.slots <- struct{}{}:
				defer func() { <-counters.slots }()
			default:
				counters.busy.Add(1)
				http.Error(w, "Camera service busy", http.StatusTooManyRequests)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			if capture != nil && r.URL.Path == "/v1/device/frame" {
				capture.ServeHTTP(w, r)
				return
			}
			proxy.ServeHTTP(w, r)
		}),
	}
	listener, err := net.Listen("tcp", bind)
	if err != nil {
		return err
	}
	defer listener.Close()
	if capture != nil {
		warmBuiltinVision("./build/watchtower-vision")
	}
	if path := os.Getenv("WATCHTOWER_GATEWAY_SOCKET"); path != "" {
		health, err := serveGatewayHealth(path, counters, capture)
		if err == nil {
			defer health.Close()
		} else {
			fmt.Fprintln(os.Stderr, "Gateway diagnostics socket is unavailable")
		}
	}
	return server.ServeTLS(listener, cert, key)
}

func main() {
	var err error
	switch {
	case len(os.Args) == 2 && os.Args[1] == "camera-adapters":
		err = cameraAdapters()
	case len(os.Args) >= 2 && os.Args[1] == "camera-probe":
		err = cameraProbeCommand(os.Args[2:])
	case len(os.Args) >= 2 && os.Args[1] == "rtsp-describe":
		err = rtspDescribeCommand(os.Args[2:])
	case len(os.Args) >= 2 && os.Args[1] == "onvif":
		err = onvifCommand(os.Args[2:])
	case len(os.Args) >= 2 && os.Args[1] == "discovery":
		err = discoveryCommand(os.Args[2:])
	case len(os.Args) >= 2 && os.Args[1] == "model":
		err = modelCommand(os.Args[2:])
	case len(os.Args) == 2 && os.Args[1] == "live-preview":
		err = livePreview(os.Stdin, os.Stdout)
	case len(os.Args) == 3 && os.Args[1] == "pairing-qr":
		err = pairingCode(os.Args[2], os.Stdin, os.Stdout)
	case len(os.Args) == 2 && os.Args[1] == "floor-plan":
		err = floorPlan(os.Stdin)
	case len(os.Args) == 6 && os.Args[1] == "backup":
		err = backupCommand(os.Args[2], os.Args[3], os.Args[4], os.Args[5])
	case len(os.Args) == 4 && os.Args[1] == "bind-media":
		err = bindMedia(os.Args[2], os.Args[3])
	case len(os.Args) == 4 && os.Args[1] == "reconcile-media":
		err = reconcileMedia(os.Args[2], os.Args[3], os.Stdout)
	case len(os.Args) == 6 && os.Args[1] == "repair-media":
		err = repairRecording(os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Stdout)
	case len(os.Args) == 3 && os.Args[1] == "purge-media":
		err = purgeRecordingBatch(os.Args[2], os.Stdin, os.Stdout)
	case len(os.Args) == 3 && os.Args[1] == "media-filesystem":
		err = filesystemUsage(os.Args[2], os.Stdout)
	case len(os.Args) == 3 && os.Args[1] == "gateway-health":
		err = readGatewayHealth(os.Args[2], os.Stdout)
	case len(os.Args) == 4 && os.Args[1] == "publish-media":
		if failure := publishVolumeFrame(os.Args[2], os.Args[3], os.Stdin); failure != nil {
			fmt.Fprintln(os.Stdout, publicationCategory(failure))
			err = errors.New("recording write failed")
		}
	case len(os.Args) == 4 && os.Args[1] == "publish-report-pack":
		err = renameWithoutReplacement(os.Args[2], os.Args[3])
	case len(os.Args) == 4 && os.Args[1] == "report-pdf":
		err = reportPDF(os.Args[2], os.Args[3], os.Stdin)
	case len(os.Args) == 5 && os.Args[1] == "alert-webhook":
		err = alertWebhook(os.Args[2], os.Args[3], os.Args[4])
	case len(os.Args) >= 5 && os.Args[1] == "lock-station":
		err = runStation(os.Args[2], os.Args[3:])
	case len(os.Args) == 4 && os.Args[1] == "jpeg":
		masks, maskErr := readMasks(os.Args[2])
		rotation, parseErr := strconv.Atoi(os.Args[3])
		if maskErr != nil || parseErr != nil {
			err = errors.New("invalid masks or rotation")
		} else {
			err = normalize(os.Stdin, masks, rotation)
		}
	case len(os.Args) == 3 && os.Args[1] == "recover-spool":
		err = recoverSpool(os.Args[2])
	case len(os.Args) == 4 && os.Args[1] == "clip":
		err = clip(os.Args[2], os.Args[3])
	case len(os.Args) == 3 && os.Args[1] == "browser-clip":
		err = browserClip(os.Args[2])
	case len(os.Args) >= 6 && os.Args[1] == "ffmpeg-sandbox":
		if runConfinedFFmpeg(os.Args[2:]) != nil {
			os.Exit(ffmpegSandboxFailure)
		}
	case len(os.Args) == 4 && os.Args[1] == "source":
		err = source(os.Args[2], os.Args[3])
	case len(os.Args) == 4 && os.Args[1] == "stream-events":
		err = streamEvents(os.Args[2], os.Args[3])
	case len(os.Args) >= 2 && os.Args[1] == "relay":
		err = relayCommand(os.Args[2:])
	case len(os.Args) == 6 && os.Args[1] == "gateway":
		err = gateway(os.Args[2], os.Args[3], os.Args[4], os.Args[5])
	default:
		err = errors.New("usage: watchtower-native jpeg MASKS ROTATION | gateway BIND UPSTREAM CERT KEY | source CONFIG PORT | clip FRAME_DIR DESTINATION")
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
