// Package imagepreview makes a blurred stand-in of a photo: a few pixels
// across, so it keeps the photo's colours but nothing that tells who is in
// it. Apps scale it up (and soften it) where a photo must not be shown, such
// as who liked you without the plan feature to see them.
package imagepreview

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png" // decoders for image.Decode
	"io"

	_ "golang.org/x/image/webp" // and WebP
)

// Width is how many pixels across a preview is. At this size a face is a
// handful of blocks of colour.
const Width = 10

// maxHeight caps tall photos, so the preview stays as small.
const maxHeight = 16

// maxInput is the most bytes read from a photo (uploads are far smaller).
const maxInput = 25 << 20

// Blurred reads a JPEG, PNG or WebP photo and returns its preview as a JPEG
// data URL ("data:image/jpeg;base64,...").
func Blurred(r io.Reader) (string, error) {
	src, _, err := image.Decode(io.LimitReader(r, maxInput))
	if err != nil {
		return "", fmt.Errorf("decoding the photo: %w", err)
	}
	b := src.Bounds()
	if b.Dx() == 0 || b.Dy() == 0 {
		return "", fmt.Errorf("the photo is empty")
	}
	h := b.Dy() * Width / b.Dx()
	h = max(1, min(h, maxHeight))

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, boxDown(src, Width, h), &jpeg.Options{Quality: 70}); err != nil {
		return "", fmt.Errorf("encoding the preview: %w", err)
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// boxDown shrinks src to w×h by averaging every pixel of each block, so no
// detail survives; a plain resize to a few pixels samples a few source pixels
// instead and could keep an eye or a mouth.
func boxDown(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+(y+1)*b.Dy()/h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+(x+1)*b.Dx()/w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, bl, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, _ := src.At(sx, sy).RGBA()
					r, g, bl, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), n+1
				}
			}
			i := dst.PixOffset(x, y)
			dst.Pix[i+0] = uint8(r / n >> 8)
			dst.Pix[i+1] = uint8(g / n >> 8)
			dst.Pix[i+2] = uint8(bl / n >> 8)
			dst.Pix[i+3] = 0xff
		}
	}
	return dst
}
