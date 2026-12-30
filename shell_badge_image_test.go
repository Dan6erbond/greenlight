package main

import (
	"image/color"
	"math"
	"testing"
)

// At every size Windows asks for (16 pixels at 100 % scaling, 24 at 150 %),
// the badge is a full circle with its text inside and centred.
func TestDrawBadge(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32} {
		for _, label := range []string{"1", "7", "9+"} {
			img, err := drawBadge(label, size)
			if err != nil {
				t.Fatal(err)
			}
			at := func(x, y int) color.NRGBA { return img.NRGBAAt(x, y) }
			// The ink's extent, by how white the opaque pixels are.
			minX, minY, maxX, maxY := size, size, -1, -1
			for y := range size {
				for x := range size {
					if a := at(x, y).A; a != at(y, x).A || a != at(size-1-x, y).A || a != at(x, size-1-y).A {
						t.Fatalf("%q at %d: the circle is not symmetric at %d,%d", label, size, x, y)
					}
					if c := at(x, y); c.G > 0x80 {
						minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
						if math.Hypot(float64(x)+0.5-float64(size)/2, float64(y)+0.5-float64(size)/2) > float64(size)/2-1 {
							t.Errorf("%q at %d: the text reaches the edge at %d,%d", label, size, x, y)
						}
					}
				}
			}
			if at(0, 0).A != 0 || at(size/2, 0).A < 0xf0 {
				t.Errorf("%q at %d: the circle does not fill the icon", label, size)
			}
			if maxX < 0 {
				t.Fatalf("%q at %d: no text", label, size)
			}
			if dx, dy := minX-(size-1-maxX), minY-(size-1-maxY); max(dx, -dx) > 1 || max(dy, -dy) > 1 {
				t.Errorf("%q at %d: the text is off centre by %d,%d", label, size, dx, dy)
			}
		}
	}
}
