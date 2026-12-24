// Package imageutil decodes comic pages and renders cached thumbnail JPEGs.
package imageutil

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"

	"komga-lite/internal/archive"
)

const (
	ThumbW = 400
	ThumbH = 600
)

// ThumbnailFromArchive renders a 400x600 JPEG cover from the given page.
// Unsupported image formats return an error; callers fall back to a placeholder.
func ThumbnailFromArchive(archivePath, entryName string) ([]byte, error) {
	a, err := archive.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	rc, err := a.Open(entryName)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	img, _, err := image.Decode(io.LimitReader(rc, 128<<20))
	if err != nil {
		return nil, err
	}
	if img == nil || img.Bounds().Empty() {
		return nil, errors.New("empty image")
	}
	return RenderThumbnail(img)
}

// RenderThumbnail crops to a 2:3 cover anchored at the top-center and encodes JPEG.
func RenderThumbnail(src image.Image) ([]byte, error) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil, errors.New("empty image")
	}
	cw, ch := sw, sh
	if float64(sw)/float64(sh) > float64(ThumbW)/float64(ThumbH) {
		cw = int(float64(sh) * float64(ThumbW) / float64(ThumbH))
	} else {
		ch = int(float64(sw) * float64(ThumbH) / float64(ThumbW))
	}
	sx := b.Min.X + (sw-cw)/2
	sy := b.Min.Y
	dst := image.NewRGBA(image.Rect(0, 0, ThumbW, ThumbH))
	// Fill background first so transparent PNGs do not turn black.
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: color.RGBA{246, 242, 234, 255}}, image.Point{}, draw.Src)
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, image.Rect(sx, sy, sx+cw, sy+ch), xdraw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 86}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Placeholder draws a branded fallback cover for archives whose first page
// cannot be decoded (AVIF/JXL, damaged files, empty books).
func Placeholder(label string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, ThumbW, ThumbH))
	// Warm vertical gradient.
	top := color.RGBA{41, 37, 36, 255}
	bottom := color.RGBA{120, 53, 15, 255}
	for y := 0; y < ThumbH; y++ {
		t := float64(y) / float64(ThumbH-1)
		c := color.RGBA{
			R: uint8(float64(top.R) + (float64(bottom.R)-float64(top.R))*t),
			G: uint8(float64(top.G) + (float64(bottom.G)-float64(top.G))*t),
			B: uint8(float64(top.B) + (float64(bottom.B)-float64(top.B))*t),
			A: 255,
		}
		draw.Draw(img, image.Rect(0, y, ThumbW, y+1), &image.Uniform{C: c}, image.Point{}, draw.Src)
	}
	// Decorative circles.
	drawCircle(img, 330, 110, 120, color.RGBA{251, 191, 36, 38})
	drawCircle(img, 70, 520, 150, color.RGBA{255, 255, 255, 16})
	// Spine highlight.
	draw.Draw(img, image.Rect(28, 0, 34, ThumbH), &image.Uniform{C: color.RGBA{255, 255, 255, 40}}, image.Point{}, draw.Src)

	letter := "K"
	for _, r := range strings.TrimSpace(label) {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			letter = strings.ToUpper(string(r))
			break
		}
	}
	face := basicfont.Face7x13
	// Draw the letter large by scaling a tiny bitmap manually.
	small := image.NewAlpha(image.Rect(0, 0, 7, 13))
	d := &font.Drawer{Dst: small, Src: image.Opaque, Face: face}
	d.Dot = fixed.P(0, 12)
	d.DrawString(letter)
	scale := 14
	offX, offY := (ThumbW-7*scale)/2, (ThumbH-13*scale)/2-20
	white := color.RGBA{255, 248, 235, 235}
	drawGlyph(img, small, offX, offY, scale, white)
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 86})
	return buf.Bytes()
}

func drawGlyph(dst *image.RGBA, mask *image.Alpha, ox, oy, scale int, c color.RGBA) {
	for y := 0; y < 13; y++ {
		for x := 0; x < 7; x++ {
			a := mask.AlphaAt(x, y).A
			if a == 0 {
				continue
			}
			r := image.Rect(ox+x*scale, oy+y*scale, ox+(x+1)*scale, oy+(y+1)*scale)
			blendRect(dst, r, c, float64(a)/255)
		}
	}
}

func blendRect(dst *image.RGBA, r image.Rectangle, c color.RGBA, alpha float64) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if !image.Pt(x, y).In(dst.Bounds()) {
				continue
			}
			bg := dst.RGBAAt(x, y)
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(float64(c.R)*alpha + float64(bg.R)*(1-alpha)),
				G: uint8(float64(c.G)*alpha + float64(bg.G)*(1-alpha)),
				B: uint8(float64(c.B)*alpha + float64(bg.B)*(1-alpha)),
				A: 255,
			})
		}
	}
}

func drawCircle(dst *image.RGBA, cx, cy, r int, c color.RGBA) {
	a := float64(c.A) / 255
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy > r*r || !image.Pt(x, y).In(dst.Bounds()) {
				continue
			}
			bg := dst.RGBAAt(x, y)
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(float64(c.R)*a + float64(bg.R)*(1-a)),
				G: uint8(float64(c.G)*a + float64(bg.G)*(1-a)),
				B: uint8(float64(c.B)*a + float64(bg.B)*(1-a)),
				A: 255,
			})
		}
	}
}
