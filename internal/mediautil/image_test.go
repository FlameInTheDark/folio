package mediautil

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func encodeTestPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return buf.Bytes()
}

func testPixel(img image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
}

func TestPrepareVisionImagePreservesAlphaAndWhitensTransparentRGB(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	// (0,0), (1,1), and (2,1) remain fully transparent with black RGB.
	img.SetNRGBA(1, 0, color.NRGBA{R: 220, G: 30, B: 40, A: 255})
	img.SetNRGBA(2, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 128})
	original := encodeTestPNG(t, img)

	got := PrepareVisionImage(original, "image/png")
	if !got.HadTransparency {
		t.Fatal("HadTransparency = false, want true")
	}
	if got.MimeType != "image/png" {
		t.Fatalf("MimeType = %q, want image/png", got.MimeType)
	}

	decoded, format, err := image.Decode(bytes.NewReader(got.Data))
	if err != nil {
		t.Fatalf("decode prepared image: %v", err)
	}
	if format != "png" {
		t.Fatalf("format = %q, want png", format)
	}
	if !imageHasTransparency(decoded) {
		t.Fatal("prepared image should contain an actual alpha channel")
	}

	for _, pt := range []image.Point{{X: 0, Y: 0}, {X: 0, Y: 1}, {X: 1, Y: 1}, {X: 2, Y: 1}} {
		if pixel := testPixel(decoded, pt.X, pt.Y); pixel != (color.NRGBA{R: 255, G: 255, B: 255, A: 0}) {
			t.Fatalf("transparent pixel %v = %+v, want white RGB with alpha 0", pt, pixel)
		}
	}
	if pixel := testPixel(decoded, 1, 0); pixel != (color.NRGBA{R: 220, G: 30, B: 40, A: 255}) {
		t.Fatalf("opaque pixel = %+v, want original color", pixel)
	}
	if pixel := testPixel(decoded, 2, 0); pixel != (color.NRGBA{R: 10, G: 20, B: 30, A: 128}) {
		t.Fatalf("semi-transparent pixel = %+v, want original color and alpha", pixel)
	}
}

func TestPrepareVisionImageConvertsTransparentGIFToPNGWithAlpha(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 2, 1), color.Palette{
		color.NRGBA{R: 0, G: 0, B: 0, A: 0},
		color.NRGBA{R: 220, G: 30, B: 40, A: 255},
	})
	img.SetColorIndex(0, 0, 0)
	img.SetColorIndex(1, 0, 1)
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode test gif: %v", err)
	}

	got := PrepareVisionImage(buf.Bytes(), "image/gif")
	if !got.HadTransparency {
		t.Fatal("HadTransparency = false, want true")
	}
	if got.MimeType != "image/png" {
		t.Fatalf("MimeType = %q, want image/png", got.MimeType)
	}
	decoded, format, err := image.Decode(bytes.NewReader(got.Data))
	if err != nil {
		t.Fatalf("decode prepared image: %v", err)
	}
	if format != "png" {
		t.Fatalf("format = %q, want png", format)
	}
	if pixel := testPixel(decoded, 0, 0); pixel != (color.NRGBA{R: 255, G: 255, B: 255, A: 0}) {
		t.Fatalf("transparent gif pixel = %+v, want white RGB with alpha 0", pixel)
	}
	if pixel := testPixel(decoded, 1, 0); pixel != (color.NRGBA{R: 220, G: 30, B: 40, A: 255}) {
		t.Fatalf("opaque gif pixel = %+v, want original color", pixel)
	}
}

func TestPrepareVisionImageLeavesOpaqueImagesUnchanged(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
		}
	}
	original := encodeTestPNG(t, img)
	got := PrepareVisionImage(original, "image/png")
	if got.HadTransparency {
		t.Fatal("HadTransparency = true, want false for opaque image")
	}
	if got.MimeType != "image/png" || !bytes.Equal(got.Data, original) {
		t.Fatal("opaque PNG should be returned unchanged")
	}

	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, img, nil); err != nil {
		t.Fatalf("encode test jpeg: %v", err)
	}
	gotJPEG := PrepareVisionImage(jpegBuf.Bytes(), "image/jpeg")
	if gotJPEG.HadTransparency {
		t.Fatal("HadTransparency = true, want false for JPEG")
	}
	if gotJPEG.MimeType != "image/jpeg" || !bytes.Equal(gotJPEG.Data, jpegBuf.Bytes()) {
		t.Fatal("JPEG should be returned unchanged")
	}
}

func TestPrepareVisionImageLeavesInvalidInputUnchanged(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("not an image")} {
		got := PrepareVisionImage(data, "application/octet-stream")
		if got.HadTransparency {
			t.Fatal("HadTransparency = true, want false for invalid input")
		}
		if got.MimeType != "application/octet-stream" || !bytes.Equal(got.Data, data) {
			t.Fatal("invalid input should be returned unchanged")
		}
	}
}
