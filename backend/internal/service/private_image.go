package service

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"sync"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	privateImageMemoryLimit    int64 = 512 << 20
	privateImageMemoryOverhead int64 = 32 << 20
)

var errPrivateImageMemory = errors.New("private image decoding capacity exhausted")
var privateImageMemory struct {
	sync.Mutex
	used int64
}

// Reserve decoded pixel buffers before opening compressed attachments.
func acquirePrivateImageMemory(width, height int) (func(), error) {
	const maxPixels = (privateImageMemoryLimit - privateImageMemoryOverhead) / 8
	pixels, valid := privateImagePixels(width, height)
	if !valid || pixels > maxPixels {
		return nil, errPrivateImageMemory
	}
	need := pixels*8 + privateImageMemoryOverhead
	privateImageMemory.Lock()
	if need > privateImageMemoryLimit-privateImageMemory.used {
		privateImageMemory.Unlock()
		return nil, errPrivateImageMemory
	}
	privateImageMemory.used += need
	privateImageMemory.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			privateImageMemory.Lock()
			privateImageMemory.used -= need
			privateImageMemory.Unlock()
		})
	}, nil
}

func privateImagePixels(width, height int) (int64, bool) {
	if width <= 0 || height <= 0 || int64(width) > math.MaxInt64/int64(height) {
		return 0, false
	}
	return int64(width) * int64(height), true
}

func privateImageMIME(format string) string {
	switch format {
	case "png", "jpeg", "webp", "gif":
		return "image/" + format
	default:
		return ""
	}
}

func privateImageExtension(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".png"
	}
}

func privateImageVariant(src image.Image, maxEdge int) ([]byte, int, int, string, error) {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || maxEdge <= 0 {
		return nil, 0, 0, "", ErrPrivateObjectInvalid
	}
	if width > maxEdge || height > maxEdge {
		if width >= height {
			height = max(1, int(int64(height)*int64(maxEdge)/int64(width)))
			width = maxEdge
		} else {
			width = max(1, int(int64(width)*int64(maxEdge)/int64(height)))
			height = maxEdge
		}
	}
	resized := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.ApproxBiLinear.Scale(resized, resized.Bounds(), src, bounds, draw.Src, nil)
	var out bytes.Buffer
	if resized.Opaque() {
		if err := jpeg.Encode(&out, resized, &jpeg.Options{Quality: 85}); err != nil {
			return nil, 0, 0, "", err
		}
		return out.Bytes(), width, height, "image/jpeg", nil
	}
	if err := png.Encode(&out, resized); err != nil {
		return nil, 0, 0, "", err
	}
	return out.Bytes(), width, height, "image/png", nil
}
