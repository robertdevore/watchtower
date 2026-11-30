package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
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
	"strings"
	"time"
)

const maxFrame = 1 << 20
const gridWidth = 16
const gridHeight = 12

type rectangle [4]int

func normalize(input io.Reader, masks []rectangle, rotation int) error {
	data, err := io.ReadAll(io.LimitReader(input, maxFrame+1))
	if err != nil || len(data) > maxFrame {
		return errors.New("invalid frame length")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < gridWidth || cfg.Height < gridHeight || cfg.Width > 1920 || cfg.Height > 1920 || cfg.Width*cfg.Height > 1920*1080 {
		return errors.New("unsupported JPEG size")
	}
	original, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid JPEG")
	}
	frame, err := upright(original, rotation)
	if err != nil {
		return err
	}
	cfg.Width, cfg.Height = frame.Bounds().Dx(), frame.Bounds().Dy()
	for _, mask := range masks {
		for _, v := range mask {
			if v < 0 || v > 1000 {
				return errors.New("invalid mask coordinate")
			}
		}
		if mask[0] >= mask[2] || mask[1] >= mask[3] {
			return errors.New("invalid mask bounds")
		}
		// Expand to JPEG MCU boundaries before encoding so covered pixels cannot
		// affect neighboring color samples. Right and bottom round outward.
		x1 := (mask[0] * cfg.Width / 1000) &^ 15
		y1 := (mask[1] * cfg.Height / 1000) &^ 15
		x2 := (((mask[2]*cfg.Width + 999) / 1000) + 15) &^ 15
		y2 := (((mask[3]*cfg.Height + 999) / 1000) + 15) &^ 15
		draw.Draw(frame, image.Rect(x1, y1, x2, y2), image.Black, image.Point{}, draw.Src)
	}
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
		return errors.New("normalized frame exceeds limit")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"jpeg":  base64.StdEncoding.EncodeToString(output.Bytes()),
		"width": cfg.Width, "height": cfg.Height, "grid": grid,
	})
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
	proxy := &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			request.Out.Host = target.Host
		},
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
			ResponseHeaderTimeout: 6 * time.Second,
			MaxConnsPerHost:       8,
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "Camera service unavailable", http.StatusBadGateway)
		},
	}
	slots := make(chan struct{}, 8)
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
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				http.Error(w, "Camera service busy", http.StatusTooManyRequests)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			proxy.ServeHTTP(w, r)
		}),
	}
	return server.ListenAndServeTLS(cert, key)
}

func main() {
	var err error
	switch {
	case len(os.Args) == 2 && os.Args[1] == "floor-plan":
		err = floorPlan(os.Stdin)
	case len(os.Args) == 6 && os.Args[1] == "backup":
		err = backupCommand(os.Args[2], os.Args[3], os.Args[4], os.Args[5])
	case len(os.Args) == 5 && os.Args[1] == "lock-station":
		err = runStation(os.Args[2], os.Args[3:])
	case len(os.Args) == 4 && os.Args[1] == "jpeg":
		var masks []rectangle
		rotation, parseErr := strconv.Atoi(os.Args[3])
		if e := json.NewDecoder(strings.NewReader(os.Args[2])).Decode(&masks); e != nil || parseErr != nil || len(masks) > 16 {
			err = errors.New("invalid masks")
		} else {
			err = normalize(os.Stdin, masks, rotation)
		}
	case len(os.Args) == 3 && os.Args[1] == "recover-spool":
		err = recoverSpool(os.Args[2])
	case len(os.Args) == 4 && os.Args[1] == "clip":
		err = clip(os.Args[2], os.Args[3])
	case len(os.Args) == 4 && os.Args[1] == "source":
		err = source(os.Args[2], os.Args[3])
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
