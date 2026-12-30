package main

import (
	"image"
	"image/color"
	"math"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// badgeRed is the badge's fill, Windows' own critical red.
var badgeRed = color.NRGBA{R: 0xc4, G: 0x2b, B: 0x1c, A: 0xff}

var badgeFont = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(gobold.TTF) })

// drawBadge draws a red circle that fills size by size pixels, with label in
// white at its centre.
func drawBadge(label string, size int) (*image.NRGBA, error) {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	r := float64(size) / 2
	for y := range size {
		for x := range size {
			// How much of the pixel the circle covers, for a smooth edge.
			d := math.Hypot(float64(x)+0.5-r, float64(y)+0.5-r)
			c := badgeRed
			c.A = uint8(math.Round(255 * min(1, max(0, r-d+0.5))))
			img.SetNRGBA(x, y, c)
		}
	}

	f, err := badgeFont()
	if err != nil {
		return nil, err
	}
	scale := 0.75
	if len(label) > 1 {
		scale = 0.6
	}
	// At 72 DPI a point is a pixel.
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size) * scale, DPI: 72})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	// Centred by the drawn digits, not by the font's line height.
	ink, _ := font.BoundString(face, label)
	centre := fixed.I(size) / 2
	d := font.Drawer{Dst: img, Src: image.White, Face: face, Dot: fixed.Point26_6{
		X: centre - (ink.Min.X+ink.Max.X)/2,
		Y: centre - (ink.Min.Y+ink.Max.Y)/2,
	}}
	d.DrawString(label)
	return img, nil
}
