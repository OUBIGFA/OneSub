// Package subtitlerender renders the existing SmartSub ASS document with the
// same packaged libass used by FFmpeg. It owns no subtitle or style rules.
package subtitlerender

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/styles"
	"github.com/OUBIGFA/OneSub/apps/desktop/locales"
)

// The fields follow libass 0.17.5's public ASS_Image ABI. Bitmap is an alpha
// mask; Color is RRGGBB followed by inverted opacity, not an RGBA pixel.
type assImage struct {
	Width, Height, Stride int32
	Bitmap                *byte
	Color                 uint32
	X, Y                  int32
	Next                  *assImage
	Kind                  int32
}

type library struct {
	init           func() uintptr
	done           func(uintptr)
	newRenderer    func(uintptr) uintptr
	freeRenderer   func(uintptr)
	readMemory     func(uintptr, *byte, uintptr, string) uintptr
	freeTrack      func(uintptr)
	addFont        func(uintptr, string, *byte, int32)
	setFonts       func(uintptr, uintptr, string, int32, uintptr, int32)
	setFrameSize   func(uintptr, int32, int32)
	setStorageSize func(uintptr, int32, int32)
	setCacheLimits func(uintptr, int32, int32)
	renderFrame    func(uintptr, uintptr, int64, *int32) *assImage
	unload         func() error
}

// Renderer serializes rendering and close. Returned images are immutable, so
// MyGo can keep displaying the last frame while the next one renders off-thread.
type Renderer struct {
	mu                   sync.Mutex
	api                  *library
	lib, renderer, track uintptr
	width, height        int
	haveFrame            bool
}

func Open(ctx context.Context, directory string, document styles.Document) (*Renderer, error) {
	// Check bytes before passing them to libass, matching the export contract.
	fonts := make([][]byte, len(document.Fonts))
	for i, font := range document.Fonts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, err := os.ReadFile(font.Path)
		if err != nil {
			return nil, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(data)) != font.SHA256 {
			return nil, errors.New(locales.ErrPreviewFontChanged())
		}
		fonts[i] = data
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	api, err := loadLibrary(directory)
	if err != nil {
		return nil, err
	}
	r := &Renderer{api: api}
	fail := func() (*Renderer, error) { r.Close(); return nil, errors.New(locales.ErrSubtitlePreview()) }
	r.lib = api.init()
	if r.lib == 0 {
		return fail()
	}
	for i, data := range fonts {
		if len(data) > 0 {
			api.addFont(r.lib, filepath.Base(document.Fonts[i].Path), &data[0], int32(len(data)))
		}
	}
	r.renderer = api.newRenderer(r.lib)
	if r.renderer == 0 {
		return fail()
	}
	// The fonts were resolved by SmartSub. Autodetection supplies any fallback
	// required by imported ASS, using the user's installed system fonts.
	api.setFonts(r.renderer, 0, document.Style.FontName, 1, 0, 1)
	api.setCacheLimits(r.renderer, 10000, 64)
	data := []byte(document.ASS)
	if len(data) == 0 {
		return fail()
	}
	r.track = api.readMemory(r.lib, &data[0], uintptr(len(data)), "UTF-8")
	runtime.KeepAlive(data)
	runtime.KeepAlive(fonts)
	if r.track == 0 {
		return fail()
	}
	if err := ctx.Err(); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

func (r *Renderer) Render(milliseconds int64, width, height int) (*image.RGBA, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.api == nil {
		return nil, false, errors.New("subtitle renderer is closed")
	}
	if width <= 0 || height <= 0 {
		return nil, false, errors.New("invalid subtitle frame size")
	}
	resized := width != r.width || height != r.height
	if resized {
		r.api.setFrameSize(r.renderer, int32(width), int32(height))
		r.api.setStorageSize(r.renderer, int32(width), int32(height))
		r.width, r.height = width, height
	}
	var changed int32
	layers := r.api.renderFrame(r.renderer, r.track, max(0, milliseconds), &changed)
	if changed == 0 && !resized && r.haveFrame {
		return nil, false, nil
	}
	r.haveFrame = true
	frame := image.NewRGBA(image.Rect(0, 0, width, height))
	for layer := layers; layer != nil; layer = layer.Next {
		blend(frame, layer)
	}
	return frame, true, nil
}

// libass returns ordered masks, including outlines and translucent boxes.
// Compose premultiplied pixels in that order for MyGo's ordinary image layer.
func blend(dst *image.RGBA, src *assImage) {
	if src.Width <= 0 || src.Height <= 0 || src.Bitmap == nil {
		return
	}
	mask := unsafe.Slice(src.Bitmap, int(src.Height-1)*int(src.Stride)+int(src.Width))
	red, green, blue, opacity := src.Color>>24, src.Color>>16&255, src.Color>>8&255, 255-(src.Color&255)
	bounds := image.Rect(int(src.X), int(src.Y), int(src.X+src.Width), int(src.Y+src.Height)).Intersect(dst.Bounds())
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			a := (uint32(mask[(y-int(src.Y))*int(src.Stride)+x-int(src.X)])*opacity + 127) / 255
			if a == 0 {
				continue
			}
			i, inv := dst.PixOffset(x, y), 255-a
			dst.Pix[i] = uint8((red*a + uint32(dst.Pix[i])*inv + 127) / 255)
			dst.Pix[i+1] = uint8((green*a + uint32(dst.Pix[i+1])*inv + 127) / 255)
			dst.Pix[i+2] = uint8((blue*a + uint32(dst.Pix[i+2])*inv + 127) / 255)
			dst.Pix[i+3] = uint8(a + (uint32(dst.Pix[i+3])*inv+127)/255)
		}
	}
}

func (r *Renderer) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.api == nil {
		return
	}
	if r.track != 0 {
		r.api.freeTrack(r.track)
	}
	if r.renderer != 0 {
		r.api.freeRenderer(r.renderer)
	}
	if r.lib != 0 {
		r.api.done(r.lib)
	}
	r.api.unload()
	r.api = nil
}
