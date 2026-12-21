package main

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func blob(size int, r image.Rectangle) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, r, &image.Uniform{color.NRGBA{200, 50, 200, 255}}, image.Point{}, draw.Src)
	return img
}

func TestFrameSubjectCentresASmallItem(t *testing.T) {
	// a small hat up and to the right, as the space tophat rendered
	out := frameSubject(blob(1024, image.Rect(490, 300, 680, 450)))
	b := out.Bounds()
	s := opaqueBounds(out)
	if s.Dx() < b.Dx()*8/10 {
		t.Errorf("subject is %d wide in a %d frame, want it to fill most of it", s.Dx(), b.Dx())
	}
	cx, cy := (s.Min.X+s.Max.X)/2-b.Min.X, (s.Min.Y+s.Max.Y)/2-b.Min.Y
	if abs(float64(cx-b.Dx()/2)) > 2 || abs(float64(cy-b.Dy()/2)) > 2 {
		t.Errorf("subject centre is (%d, %d) in a %dx%d frame", cx, cy, b.Dx(), b.Dy())
	}
}

func TestFrameSubjectLeavesFramedAndBlankRenders(t *testing.T) {
	framed := blob(1024, image.Rect(100, 150, 924, 874))
	if out := frameSubject(framed); out != image.Image(framed) {
		t.Error("a render that fills its frame was reframed")
	}
	blank := blob(1024, image.Rectangle{})
	if out := frameSubject(blank); out != image.Image(blank) {
		t.Error("a blank render was reframed")
	}
}
