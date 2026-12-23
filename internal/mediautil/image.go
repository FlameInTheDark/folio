package mediautil

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const maxVisionImagePixels = 40_000_000

// VisionImage is an image prepared for sending to a vision model.
type VisionImage struct {
	Data            []byte
	MimeType        string
	HadTransparency bool
}

// PrepareVisionImage prepares an image for sending to a vision model.
//
// Transparent images are re-encoded as PNG with their actual alpha channel
// preserved. Fully transparent pixels also get white RGB values under alpha 0:
// many vision backends drop the alpha channel before model inference, which
// would otherwise expose the common black RGB values hidden under transparent
// pixels and make the model see a solid black fill. Opaque images and
// undecodable inputs are returned unchanged.
func PrepareVisionImage(data []byte, mimeType string) VisionImage {
	out := VisionImage{Data: data, MimeType: mimeType}
	if len(data) == 0 {
		return out
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return out
	}
	if format == "jpeg" {
		return out
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxVisionImagePixels {
		return out
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || !imageHasTransparency(img) {
		return out
	}
	bounds := img.Bounds()
	rect := image.Rect(0, 0, bounds.Dx(), bounds.Dy())
	dst := image.NewNRGBA(rect)
	draw.Draw(dst, rect, img, bounds.Min, draw.Src)
	for y := 0; y < rect.Dy(); y++ {
		row := dst.Pix[y*dst.Stride : y*dst.Stride+rect.Dx()*4]
		for x := 0; x < rect.Dx(); x++ {
			offset := x * 4
			if row[offset+3] == 0 {
				row[offset] = 0xff
				row[offset+1] = 0xff
				row[offset+2] = 0xff
			}
		}
	}

	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, dst); err != nil {
		return out
	}
	out.Data = buf.Bytes()
	out.MimeType = "image/png"
	out.HadTransparency = true
	return out
}

func imageHasTransparency(img image.Image) bool {
	if opaque, ok := img.(interface{ Opaque() bool }); ok {
		return !opaque.Opaque()
	}
	bounds := img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			_, _, _, alpha := img.At(x, y).RGBA()
			if alpha != 0xffff {
				return true
			}
		}
	}
	return false
}
