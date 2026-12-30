package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/jobs"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Still pictures enter the timeline as transparent video: a single frame
// repeated at one frame a second in QuickTime Animation (RLE), which stores
// an unchanged frame in a few bytes and keeps the alpha channel. Preview and
// export then treat them as any other clip, at the project frame rate.
var stillExtensions = []string{".png", ".jpg", ".jpeg", ".webp", ".bmp"}

// stillSeconds bounds how long a still clip can be stretched.
const stillSeconds = 600

func isStillFile(path string) bool {
	return slices.Contains(stillExtensions, strings.ToLower(filepath.Ext(path)))
}

// stillClip converts a picture once; a changed picture gets a new clip.
func stillClip(ctx context.Context, ff, cacheDir, src string) (string, error) {
	info, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d|v1", src, info.Size(), info.ModTime().UnixNano()))
	out := filepath.Join(cacheDir, fmt.Sprintf("%x.mov", sum[:12]))
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		return out, nil
	}
	if err = os.MkdirAll(cacheDir, 0700); err != nil {
		return "", err
	}
	tmp := out + ".part.mov"
	cmd := jobs.CommandContext(ctx, ff, "-nostdin", "-y", "-v", "error", "-loop", "1", "-framerate", "1", "-i", src, "-t", fmt.Sprint(stillSeconds),
		"-vf", "scale='min(2160,iw)':'min(2160,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2,format=argb", "-an", "-c:v", "qtrle", tmp)
	if err = jobs.Run(ctx, cmd, nil); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return out, os.Rename(tmp, out)
}

// stillClipForDuration encodes a still image clip with a specific duration when
// durationMs > 0, or delegates to stillClip for timeline-length stills.
func stillClipForDuration(ctx context.Context, ff, cacheDir, src string, durationMs int64) (string, error) {
	if durationMs <= 0 {
		return stillClip(ctx, ff, cacheDir, src)
	}
	info, err := os.Stat(src)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d|%d|v1", src, info.Size(), info.ModTime().UnixNano(), durationMs))
	out := filepath.Join(cacheDir, fmt.Sprintf("%x.mov", sum[:12]))
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		return out, nil
	}
	if err = os.MkdirAll(cacheDir, 0700); err != nil {
		return "", err
	}
	tmp := out + ".part.mov"
	cmd := jobs.CommandContext(ctx, ff, "-nostdin", "-y", "-v", "error", "-loop", "1", "-framerate", "30", "-i", src, "-t", seconds(durationMs),
		"-vf", "scale='min(2160,iw)':'min(2160,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2,format=argb", "-an", "-c:v", "qtrle", tmp)
	if err = jobs.Run(ctx, cmd, nil); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return out, os.Rename(tmp, out)
}

// hasAlpha reports a video stream that carries transparency.
func hasAlpha(info media.Info) bool {
	for _, s := range info.Streams {
		if s.CodecType == "video" && s.Disposition.AttachedPic == 0 {
			f := s.PixFmt
			return strings.HasPrefix(f, "yuva") || strings.HasPrefix(f, "gbrap") || slices.Contains([]string{"argb", "rgba", "abgr", "bgra", "ya8", "ya16le", "ya16be", "rgba64le", "rgba64be", "bgra64le", "bgra64be"}, f)
		}
	}
	return false
}

// savePNG writes a picture whole, or reports why it could not.
func savePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if err = png.Encode(f, img); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err = f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// emojiImage draws an emoji with the system's colour emoji font. The text
// system draws on an opaque surface, so it draws twice, on white and on
// black: the difference of the two gives each pixel's coverage, and the black
// render divided by it gives the colour.
func emojiImage(emoji string, size int) *image.RGBA {
	render := func(bg style.Color) *image.RGBA {
		tt := ui.NewTester(func() {
			ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(bg), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Text(emoji).Style(style.FontSize(float32(size)*0.6), style.NoWrap(true))
			})
		}, float32(size), float32(size))
		tt.Frame()
		return tt.Image()
	}
	white, black := render(style.RGB(255, 255, 255)), render(style.RGB(0, 0, 0))
	out := image.NewRGBA(white.Rect)
	for i := 0; i+3 < len(out.Pix); i += 4 {
		diff := (int(white.Pix[i]) - int(black.Pix[i]) + int(white.Pix[i+1]) - int(black.Pix[i+1]) + int(white.Pix[i+2]) - int(black.Pix[i+2])) / 3
		a := max(0, min(255, 255-diff))
		if a == 0 {
			continue
		}
		// image.RGBA is premultiplied, which is what the black render holds.
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = min(black.Pix[i], uint8(a)), min(black.Pix[i+1], uint8(a)), min(black.Pix[i+2], uint8(a)), uint8(a)
	}
	return out
}

// iconImage draws a line icon in one colour on a transparent square.
func iconImage(svg *ui.SVG, size int, ink color.Color) *image.RGBA {
	return svg.Image(size, size, ink)
}
