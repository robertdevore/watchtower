package main

import (
	"image"
	"image/color"
	"testing"
)

func TestPolygonMaskUsesGeometryAndCompleteMCUs(t *testing.T) {
	masks, err := readMasks(`[{"points":[[0,0],[760,0],[0,760]]}]`)
	if err != nil {
		t.Fatal(err)
	}
	frame := image.NewRGBA(image.Rect(0, 0, 176, 176))
	white := color.RGBA{255, 255, 255, 255}
	for y := 0; y < 176; y++ {
		for x := 0; x < 176; x++ {
			frame.SetRGBA(x, y, white)
		}
	}
	applyMasks(frame, masks)
	for _, point := range []image.Point{{X: 19, Y: 18}, {X: 78, Y: 79}} {
		// The latter sample is outside the polygon but in an intersecting MCU.
		if pixel := frame.RGBAAt(point.X, point.Y); pixel != (color.RGBA{A: 255}) {
			t.Errorf("pixel %v should be black, got %v", point, pixel)
		}
	}
	if frame.RGBAAt(110, 110) != white {
		t.Error("pixels outside intersecting MCUs must remain visible")
	}
}
