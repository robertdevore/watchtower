package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
)

const previewWidth = 320
const previewHeight = 240

func livePreview(input io.Reader, output io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(input, maxFrame+1))
	if err != nil || len(data) > maxFrame {
		return errors.New("invalid live preview input length")
	}
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < gridWidth || config.Height < gridHeight ||
		config.Width > 1920 || config.Height > 1920 || config.Width*config.Height > 1920*1080 {
		return errors.New("invalid live preview dimensions")
	}
	if config.Width <= previewWidth && config.Height <= previewHeight {
		return json.NewEncoder(output).Encode(data)
	}

	source, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid live preview JPEG")
	}
	width, height := previewWidth, previewHeight
	if config.Width*previewHeight >= config.Height*previewWidth {
		height = max(1, config.Height*previewWidth/config.Width)
	} else {
		width = max(1, config.Width*previewHeight/config.Height)
	}
	preview := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		sourceY := (2*y + 1) * config.Height / (2 * height)
		for x := 0; x < width; x++ {
			sourceX := (2*x + 1) * config.Width / (2 * width)
			preview.Set(x, y, source.At(sourceX, sourceY))
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, preview, &jpeg.Options{Quality: 65}); err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(encoded.Bytes())
}
