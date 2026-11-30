package imagepreview

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func photo(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// A fine checkerboard: detail a preview must not keep.
			if (x/2+y/2)%2 == 0 {
				img.Set(x, y, color.RGBA{220, 40, 60, 255})
			} else {
				img.Set(x, y, color.RGBA{20, 20, 30, 255})
			}
		}
	}
	return img
}

func decodePreview(t *testing.T, s string) image.Image {
	t.Helper()
	const prefix = "data:image/jpeg;base64,"
	if !strings.HasPrefix(s, prefix) {
		t.Fatalf("preview %q is not a JPEG data URL", s[:min(40, len(s))])
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, prefix))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestBlurredIsTinyAndKeepsTheShape(t *testing.T) {
	for _, tc := range []struct {
		name         string
		w, h         int
		wantW, wantH int
	}{
		{"portrait 4:5", 800, 1000, Width, 12},
		{"landscape", 1200, 600, Width, 5},
		{"very tall is capped", 300, 3000, Width, maxHeight},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := png.Encode(&buf, photo(tc.w, tc.h)); err != nil {
				t.Fatal(err)
			}
			got, err := Blurred(&buf)
			if err != nil {
				t.Fatal(err)
			}
			b := decodePreview(t, got).Bounds()
			if b.Dx() != tc.wantW || b.Dy() != tc.wantH {
				t.Fatalf("preview is %dx%d, want %dx%d", b.Dx(), b.Dy(), tc.wantW, tc.wantH)
			}
			if len(got) > 2000 {
				t.Fatalf("preview is %d bytes, want a small inline image", len(got))
			}
		})
	}
}

// The checkerboard averages out: no pixel of the preview is close to either
// of its two colours.
func TestBlurredAveragesDetailAway(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, photo(400, 500), &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	got, err := Blurred(&buf)
	if err != nil {
		t.Fatal(err)
	}
	img := decodePreview(t, got)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, _, _, _ := img.At(x, y).RGBA()
			if r>>8 > 200 || r>>8 < 40 {
				t.Fatalf("pixel %d,%d keeps the photo's detail (red %d)", x, y, r>>8)
			}
		}
	}
}

func TestBlurredRefusesWhatIsNotAPhoto(t *testing.T) {
	if _, err := Blurred(strings.NewReader("not an image")); err == nil {
		t.Fatal("a non-image gave a preview")
	}
}
