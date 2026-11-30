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
	"strings"
	"time"
)

const maxFrame = 1 << 20
const gridWidth = 16
const gridHeight = 12

type rectangle [4]int

func normalize(input io.Reader, masks []rectangle) error {
	data, err := io.ReadAll(io.LimitReader(input, maxFrame+1))
	if err != nil || len(data) > maxFrame {
		return errors.New("invalid frame length")
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < gridWidth || cfg.Height < gridHeight || cfg.Width > 1920 || cfg.Height > 1080 {
		return errors.New("unsupported JPEG size")
	}
	original, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid JPEG")
	}
	frame := image.NewRGBA(original.Bounds())
	draw.Draw(frame, frame.Bounds(), original, original.Bounds().Min, draw.Src)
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
	case len(os.Args) == 3 && os.Args[1] == "jpeg":
		var masks []rectangle
		if e := json.NewDecoder(strings.NewReader(os.Args[2])).Decode(&masks); e != nil || len(masks) > 16 {
			err = errors.New("invalid masks")
		} else {
			err = normalize(os.Stdin, masks)
		}
	case len(os.Args) == 6 && os.Args[1] == "gateway":
		err = gateway(os.Args[2], os.Args[3], os.Args[4], os.Args[5])
	default:
		err = errors.New("usage: watchtower-native jpeg MASKS | gateway BIND UPSTREAM CERT KEY")
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
