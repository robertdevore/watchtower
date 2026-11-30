package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
)

func floorPlan(input io.Reader) error {
	raw, err := io.ReadAll(io.LimitReader(input, maxFrame+1))
	if err != nil || len(raw) > maxFrame {
		return errors.New("invalid floor plan size")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width < 32 || cfg.Height < 32 ||
		cfg.Width > 1920 || cfg.Height > 1920 || cfg.Width*cfg.Height > 1920*1080 {
		return errors.New("unsupported floor plan format or dimensions")
	}
	source, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return errors.New("invalid floor plan image")
	}
	// Composite transparency onto white before stripping the source metadata.
	page := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	draw.Draw(page, page.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(page, page.Bounds(), source, source.Bounds().Min, draw.Over)
	var normalized bytes.Buffer
	if err := jpeg.Encode(&normalized, page, &jpeg.Options{Quality: 86}); err != nil || normalized.Len() > maxFrame {
		return errors.New("normalized floor plan exceeds the byte limit")
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{
		"jpeg": base64.StdEncoding.EncodeToString(normalized.Bytes()), "width": cfg.Width, "height": cfg.Height,
	})
}
