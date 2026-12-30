package pictures

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

// Marked lays what is drawn on a photo over it, and returns that as a JPEG of the same size. marks is a PNG that is
// see-through where nothing is drawn. It can be smaller than the photo, and is then stretched over it.
func Marked(photo, marks []byte) ([]byte, error) {
	under, err := jpeg.Decode(bytes.NewReader(photo))
	if err != nil {
		return nil, err
	}
	over, err := png.Decode(bytes.NewReader(marks))
	if err != nil {
		return nil, err
	}
	whole := image.NewRGBA(image.Rectangle{Max: under.Bounds().Size()})
	draw.Draw(whole, whole.Bounds(), under, under.Bounds().Min, draw.Src)
	if over.Bounds().Size() == whole.Bounds().Size() {
		draw.Draw(whole, whole.Bounds(), over, over.Bounds().Min, draw.Over)
	} else {
		draw.BiLinear.Scale(whole, whole.Bounds(), over, over.Bounds(), draw.Over, nil)
	}
	var out bytes.Buffer
	err = jpeg.Encode(&out, whole, &jpeg.Options{Quality: fullQuality})
	return out.Bytes(), err
}
