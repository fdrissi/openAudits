package testkit

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"
)

// The colours of the four quarters of Quarters: left top, right top, left bottom, right bottom.
var Red, Green, Blue, Yellow = color.RGBA{200, 30, 30, 255}, color.RGBA{30, 160, 30, 255}, color.RGBA{30, 30, 200, 255}, color.RGBA{220, 200, 30, 255}

// Quarters is a picture that shows which way up it is.
func Quarters(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	w, h := width/2, height/2
	for _, part := range []struct {
		r image.Rectangle
		c color.RGBA
	}{
		{image.Rect(0, 0, w, h), Red}, {image.Rect(w, 0, width, h), Green},
		{image.Rect(0, h, w, height), Blue}, {image.Rect(w, h, width, height), Yellow},
	} {
		draw.Draw(img, part.r, image.NewUniform(part.c), image.Point{}, draw.Src)
	}
	return img
}

// JPEG is Quarters as a phone would store it.
func JPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	var body bytes.Buffer
	if err := jpeg.Encode(&body, Quarters(width, height), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}

// WithExif adds what a phone writes down with a photo: which way it was held (1 to 8) and where, 38 degrees north.
func WithExif(photo []byte, orientation uint16) []byte {
	order := binary.BigEndian
	tiff := []byte("MM\x00\x2a\x00\x00\x00\x08")
	entry := func(tag, kind uint16, count uint32, value []byte) {
		tiff = order.AppendUint16(tiff, tag)
		tiff = order.AppendUint16(tiff, kind)
		tiff = order.AppendUint32(tiff, count)
		tiff = append(tiff, append(value, make([]byte, 4-len(value))...)...)
	}
	const gps, latitude = 8 + 2 + 2*12 + 4, 8 + 2 + 2*12 + 4 + 2 + 2*12 + 4
	tiff = order.AppendUint16(tiff, 2)
	entry(0x0112, 3, 1, order.AppendUint16(nil, orientation))
	entry(0x8825, 4, 1, order.AppendUint32(nil, gps))
	tiff = order.AppendUint32(tiff, 0)
	tiff = order.AppendUint16(tiff, 2)
	entry(1, 2, 2, []byte("N\x00"))
	entry(2, 5, 3, order.AppendUint32(nil, latitude))
	tiff = order.AppendUint32(tiff, 0)
	for _, n := range []uint32{38, 1, 43, 1, 12, 1} {
		tiff = order.AppendUint32(tiff, n)
	}
	part := append([]byte("Exif\x00\x00"), tiff...)
	out := order.AppendUint16([]byte("\xff\xd8\xff\xe1"), uint16(len(part)+2))
	return append(append(out, part...), photo[2:]...)
}
