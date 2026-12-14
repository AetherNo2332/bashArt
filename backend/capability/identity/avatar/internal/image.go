// Package internal holds the pure image pipeline of the avatar subpackage: the
// bounded inspection, the box downscale and the PNG re-encode.
package internal

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"

	// Format decoders are registered by importing their packages.
	_ "image/gif"
	_ "image/jpeg"
)

// Limits. MaxPixels is checked against the header before the full decode.
const (
	MaxBytes        = 5 << 20
	MaxPixels       = 16_000_000
	MaxDimension    = 512
	MaxSourceEdge   = 20_000
	imageFormatPNG  = "png"
	imageFormatJPEG = "jpeg"
	imageFormatGIF  = "gif"
)

// ErrRejected is the single classification of every refused image.
var ErrRejected = errors.New("avatar: image rejected")

// Inspect validates the byte cap, the format allowlist and the pixel cap using
// only the header.
func Inspect(data []byte) (Info, error) {
	if len(data) == 0 {
		return Info{}, fmt.Errorf("%w: empty payload", ErrRejected)
	}
	if len(data) > MaxBytes {
		return Info{}, fmt.Errorf("%w: %d bytes exceeds the %d byte cap", ErrRejected, len(data), MaxBytes)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Info{}, fmt.Errorf("%w: undecodable image", ErrRejected)
	}
	if format != imageFormatPNG && format != imageFormatJPEG && format != imageFormatGIF {
		return Info{}, fmt.Errorf("%w: unsupported format %q", ErrRejected, format)
	}
	width, height := config.Width, config.Height
	if width <= 0 || height <= 0 {
		return Info{}, fmt.Errorf("%w: non-positive dimensions", ErrRejected)
	}
	if width > MaxSourceEdge || height > MaxSourceEdge {
		return Info{}, fmt.Errorf("%w: edge above %dpx", ErrRejected, MaxSourceEdge)
	}
	if int64(width)*int64(height) > MaxPixels {
		return Info{}, fmt.Errorf("%w: %dx%d exceeds the %d pixel cap", ErrRejected, width, height, MaxPixels)
	}
	return Info{Width: width, Height: height, Bytes: len(data), Format: format}, nil
}

// Normalize decodes a validated image, downscales it to fit MaxDimension and
// re-encodes it as PNG. It never upscales.
func Normalize(data []byte) ([]byte, error) {
	if _, err := Inspect(data); err != nil {
		return nil, err
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: undecodable image", ErrRejected)
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	dstW, dstH := fit(width, height)
	var out image.Image = src
	if dstW != width || dstH != height {
		out = Box(src, dstW, dstH)
	}
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	if err := encoder.Encode(&buf, out); err != nil {
		return nil, fmt.Errorf("%w: png encode failed", ErrRejected)
	}
	return buf.Bytes(), nil
}

// fit computes the destination size: longest side clamped to MaxDimension,
// aspect ratio preserved, never enlarged.
func fit(width, height int) (int, int) {
	if width <= MaxDimension && height <= MaxDimension {
		return width, height
	}
	if width >= height {
		scaled := height * MaxDimension / width
		if scaled < 1 {
			scaled = 1
		}
		return MaxDimension, scaled
	}
	scaled := width * MaxDimension / height
	if scaled < 1 {
		scaled = 1
	}
	return scaled, MaxDimension
}

// Box downscales with a box filter (the average of every source pixel that maps
// to one destination pixel). It is deliberately local: no third-party resizer.
func Box(src image.Image, dstW, dstH int) *image.NRGBA {
	bounds := src.Bounds()
	srcW, srcH := bounds.Dx(), bounds.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		y0 := y * srcH / dstH
		y1 := (y + 1) * srcH / dstH
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < dstW; x++ {
			x0 := x * srcW / dstW
			x1 := (x + 1) * srcW / dstW
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, b, a, count uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pr, pg, pb, pa := src.At(bounds.Min.X+sx, bounds.Min.Y+sy).RGBA()
					r += uint64(pr)
					g += uint64(pg)
					b += uint64(pb)
					a += uint64(pa)
					count++
				}
			}
			if count == 0 {
				continue
			}
			offset := dst.PixOffset(x, y)
			dst.Pix[offset+0] = uint8(r / count >> 8)
			dst.Pix[offset+1] = uint8(g / count >> 8)
			dst.Pix[offset+2] = uint8(b / count >> 8)
			dst.Pix[offset+3] = uint8(a / count >> 8)
		}
	}
	return dst
}
