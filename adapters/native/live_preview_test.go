package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestLivePreviewBounds(t *testing.T) {
	for _, example := range []struct{ w, h, outW, outH int }{
		{1920, 1080, 320, 180},
		{360, 640, 135, 240},
		{160, 120, 160, 120},
	} {
		source := image.NewRGBA(image.Rect(0, 0, example.w, example.h))
		source.Set(example.w-1, example.h-1, color.White)
		var original, output bytes.Buffer
		if err := jpeg.Encode(&original, source, nil); err != nil {
			t.Fatal(err)
		}
		if err := livePreview(bytes.NewReader(original.Bytes()), &output); err != nil {
			t.Fatal(err)
		}
		var preview []byte
		if err := json.Unmarshal(output.Bytes(), &preview); err != nil {
			t.Fatal(err)
		}
		config, err := jpeg.DecodeConfig(bytes.NewReader(preview))
		if err != nil || config.Width != example.outW || config.Height != example.outH {
			t.Fatalf("%dx%d yielded %dx%d, error %v", example.w, example.h, config.Width, config.Height, err)
		}
		if example.w == example.outW && !bytes.Equal(preview, original.Bytes()) {
			t.Fatal("small frame was re-encoded")
		}
	}
}
