package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
)

type maskRegion struct {
	rect   rectangle
	points []image.Point
}

func readMasks(encoded string) ([]maskRegion, error) {
	var inputs []json.RawMessage
	if json.Unmarshal([]byte(encoded), &inputs) != nil || len(inputs) > 32 {
		return nil, errors.New("invalid masks")
	}
	masks := make([]maskRegion, 0, len(inputs))
	for _, input := range inputs {
		input = bytes.TrimSpace(input)
		if len(input) == 0 {
			return nil, errors.New("invalid mask")
		}
		if input[0] == '[' {
			var values []int
			if json.Unmarshal(input, &values) != nil || len(values) != 4 {
				return nil, errors.New("invalid mask rectangle")
			}
			mask := rectangle{values[0], values[1], values[2], values[3]}
			if mask[0] < 0 || mask[1] < 0 || mask[2] > 1000 || mask[3] > 1000 || mask[0] >= mask[2] || mask[1] >= mask[3] {
				return nil, errors.New("invalid mask bounds")
			}
			masks = append(masks, maskRegion{rect: mask})
			continue
		}
		var polygon struct {
			Points [][]int `json:"points"`
		}
		if json.Unmarshal(input, &polygon) != nil || len(polygon.Points) < 3 || len(polygon.Points) > 12 {
			return nil, errors.New("invalid mask polygon")
		}
		mask := maskRegion{rect: rectangle{1000, 1000, 0, 0}}
		for _, value := range polygon.Points {
			if len(value) != 2 || value[0] < 0 || value[0] > 1000 || value[1] < 0 || value[1] > 1000 {
				return nil, errors.New("invalid polygon coordinates")
			}
			x, y := value[0], value[1]
			mask.points = append(mask.points, image.Pt(x, y))
			mask.rect[0], mask.rect[1] = min(mask.rect[0], x), min(mask.rect[1], y)
			mask.rect[2], mask.rect[3] = max(mask.rect[2], x), max(mask.rect[3], y)
		}
		if mask.rect[0] >= mask.rect[2] || mask.rect[1] >= mask.rect[3] {
			return nil, errors.New("empty mask polygon")
		}
		masks = append(masks, mask)
	}
	return masks, nil
}

func inClosedBounds(rect image.Rectangle, point image.Point) bool {
	return point.X >= rect.Min.X && point.X <= rect.Max.X && point.Y >= rect.Min.Y && point.Y <= rect.Max.Y
}

func turn(a, b, c image.Point) int {
	return (b.X-a.X)*(c.Y-a.Y) - (b.Y-a.Y)*(c.X-a.X)
}

func onLine(a, b, p image.Point) bool {
	return p.X >= min(a.X, b.X) && p.X <= max(a.X, b.X) &&
		p.Y >= min(a.Y, b.Y) && p.Y <= max(a.Y, b.Y)
}

func edgeIntersects(a, b, c, d image.Point) bool {
	p, q, r, s := turn(a, b, c), turn(a, b, d), turn(c, d, a), turn(c, d, b)
	if (p == 0 && onLine(a, b, c)) || (q == 0 && onLine(a, b, d)) ||
		(r == 0 && onLine(c, d, a)) || (s == 0 && onLine(c, d, b)) {
		return true
	}
	return p != 0 && q != 0 && r != 0 && s != 0 && (p < 0) != (q < 0) && (r < 0) != (s < 0)
}

func polygonTouches(points []image.Point, rect image.Rectangle) bool {
	corners := [4]image.Point{rect.Min, {X: rect.Max.X, Y: rect.Min.Y}, rect.Max, {X: rect.Min.X, Y: rect.Max.Y}}
	inside := false
	for i, a := range points {
		b := points[(i+1)%len(points)]
		if inClosedBounds(rect, a) {
			return true
		}
		for j, corner := range corners {
			if edgeIntersects(a, b, corner, corners[(j+1)%4]) {
				return true
			}
		}
		if (a.Y > rect.Min.Y) != (b.Y > rect.Min.Y) {
			x := float64(a.X) + float64((b.X-a.X)*(rect.Min.Y-a.Y))/float64(b.Y-a.Y)
			if float64(rect.Min.X) < x {
				inside = !inside
			}
		}
	}
	return inside
}

func applyMasks(frame *image.RGBA, masks []maskRegion) {
	width, height := frame.Bounds().Dx(), frame.Bounds().Dy()
	for _, mask := range masks {
		// Black out complete JPEG MCUs touched by a privacy region so
		// masked pixels cannot contribute to neighboring chroma samples.
		left := (mask.rect[0] * width / 1000) &^ 15
		top := (mask.rect[1] * height / 1000) &^ 15
		right := ((mask.rect[2]*width+999)/1000 + 15) &^ 15
		bottom := ((mask.rect[3]*height+999)/1000 + 15) &^ 15
		if len(mask.points) == 0 {
			draw.Draw(frame, image.Rect(left, top, right, bottom), image.Black, image.Point{}, draw.Src)
			continue
		}
		for y := top; y < bottom; y += 16 {
			for x := left; x < right; x += 16 {
				bounds := image.Rect(x*1000/width, y*1000/height,
					((x+16)*1000+width-1)/width, ((y+16)*1000+height-1)/height)
				if polygonTouches(mask.points, bounds) {
					draw.Draw(frame, image.Rect(x, y, x+16, y+16), image.Black, image.Point{}, draw.Src)
				}
			}
		}
	}
}
