// Package pictures turns a picture from a phone into the copies the app shows. Every copy is encoded again, so
// nothing that was hidden in the file survives, such as the place where it was taken.
package pictures

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	"github.com/gen2brain/heic"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// MaxPixels is the largest picture that is opened. More than a phone makes, and little enough for the memory.
const MaxPixels = 50_000_000

var (
	ErrUnreadable = errors.New("this is not a JPEG, PNG, WebP or HEIC picture that can be read")
	ErrTooLarge   = errors.New("the picture has too many pixels")
)

// The names of the copies: as it came, for the report, and for lists.
const (
	Full   = "full"
	Report = "report"
	Thumb  = "thumb"
)

// The longest side and the JPEG quality of the smaller copies.
const (
	reportSide, reportQuality = 1600, 80
	thumbSide, thumbQuality   = 320, 75
	fullQuality               = 90
)

func init() {
	// Never a library that happens to be on the computer: every server reads HEIC with the same code.
	heic.ForceWasmMode = true
}

// Copy is one JPEG.
type Copy struct {
	Name string
	Body []byte
}

// Picture has the size of the full copy, which is upright.
type Picture struct {
	Width, Height int
	Copies        []Copy
}

type format struct {
	config func([]byte) (image.Config, error)
	decode func([]byte) (image.Image, error)
}

func from[T any](read func(*bytes.Reader) (T, error)) func([]byte) (T, error) {
	return func(data []byte) (T, error) { return read(bytes.NewReader(data)) }
}

var (
	jpegFormat = format{from(func(r *bytes.Reader) (image.Config, error) { return jpeg.DecodeConfig(r) }), from(func(r *bytes.Reader) (image.Image, error) { return jpeg.Decode(r) })}
	pngFormat  = format{from(func(r *bytes.Reader) (image.Config, error) { return png.DecodeConfig(r) }), from(func(r *bytes.Reader) (image.Image, error) { return png.Decode(r) })}
	webpFormat = format{from(func(r *bytes.Reader) (image.Config, error) { return webp.DecodeConfig(r) }), from(func(r *bytes.Reader) (image.Image, error) { return webp.Decode(r) })}
	// The decoder of HEIC turns the picture upright itself.
	heicFormat = format{from(func(r *bytes.Reader) (image.Config, error) { return heic.DecodeConfig(r) }), from(func(r *bytes.Reader) (image.Image, error) { return heic.Decode(r) })}
)

// formatOf looks at the first bytes only. A name or a type that came along says nothing.
func formatOf(data []byte) (format, bool) {
	switch {
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		return jpegFormat, true
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return pngFormat, true
	case len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return webpFormat, true
	case len(data) > 12 && string(data[4:8]) == "ftyp":
		switch string(data[8:12]) {
		case "heic", "heix", "heim", "heis", "mif1", "msf1":
			return heicFormat, true
		}
	}
	return format{}, false
}

// Make opens a picture and makes its copies. The size is read from the header first, so a small file that
// says it is huge is refused before anything is opened.
func Make(data []byte) (picture Picture, err error) {
	// A decoder that trips over a broken file must not take the server with it.
	defer func() {
		if crash := recover(); crash != nil {
			err = fmt.Errorf("%w: %v", ErrUnreadable, crash)
		}
	}()
	f, ok := formatOf(data)
	if !ok {
		return picture, ErrUnreadable
	}
	config, err := f.config(data)
	if err != nil {
		return picture, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	if err := checkSize(config.Width, config.Height); err != nil {
		return picture, err
	}
	source, err := f.decode(data)
	if err != nil {
		return picture, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	size := source.Bounds().Size()
	if err := checkSize(size.X, size.Y); err != nil {
		return picture, err
	}
	full := upright(onWhite(source), orientation(data))
	report := scaled(full, reportSide)
	thumb := scaled(report, thumbSide)

	size = full.Bounds().Size()
	picture.Width, picture.Height = size.X, size.Y
	for _, c := range []struct {
		name    string
		image   image.Image
		quality int
	}{{Full, full, fullQuality}, {Report, report, reportQuality}, {Thumb, thumb, thumbQuality}} {
		var body bytes.Buffer
		if err := jpeg.Encode(&body, c.image, &jpeg.Options{Quality: c.quality}); err != nil {
			return Picture{}, err
		}
		picture.Copies = append(picture.Copies, Copy{c.name, body.Bytes()})
	}
	return picture, nil
}

func checkSize(width, height int) error {
	if width <= 0 || height <= 0 {
		return ErrUnreadable
	}
	if width > MaxPixels/height {
		return ErrTooLarge
	}
	return nil
}

// onWhite puts a picture with see-through parts on white. A JPEG would show them black.
func onWhite(source image.Image) image.Image {
	if o, ok := source.(interface{ Opaque() bool }); ok && o.Opaque() {
		return source
	}
	out := image.NewRGBA(image.Rectangle{Max: source.Bounds().Size()})
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), source, source.Bounds().Min, draw.Over)
	return out
}

func scaled(source image.Image, longest int) image.Image {
	size := source.Bounds().Size()
	most := max(size.X, size.Y)
	if most <= longest {
		return source
	}
	out := image.NewRGBA(image.Rect(0, 0, max(1, size.X*longest/most), max(1, size.Y*longest/most)))
	draw.BiLinear.Scale(out, out.Bounds(), source, source.Bounds(), draw.Src, nil)
	return out
}

// upright turns a picture the way its camera was held. The orientation is the one of EXIF, 1 to 8.
func upright(source image.Image, orientation int) image.Image {
	if orientation <= 1 {
		return source
	}
	size := source.Bounds().Size()
	in := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(in, in.Bounds(), source, source.Bounds().Min, draw.Src)
	w, h := size.X, size.Y
	if orientation >= 5 {
		w, h = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			// Where this point is in the picture as it was stored.
			var fromX, fromY int
			switch orientation {
			case 2:
				fromX, fromY = w-1-x, y
			case 3:
				fromX, fromY = w-1-x, h-1-y
			case 4:
				fromX, fromY = x, h-1-y
			case 5:
				fromX, fromY = y, x
			case 6:
				fromX, fromY = y, w-1-x
			case 7:
				fromX, fromY = h-1-y, w-1-x
			case 8:
				fromX, fromY = h-1-y, x
			}
			to, from := out.PixOffset(x, y), in.PixOffset(fromX, fromY)
			copy(out.Pix[to:to+4], in.Pix[from:from+4])
		}
	}
	return out
}

// orientation finds the EXIF orientation of a JPEG. It is 1, upright, for everything else and when there is none.
func orientation(data []byte) int {
	if !bytes.HasPrefix(data, []byte("\xff\xd8")) {
		return 1
	}
	for at := 2; at+4 <= len(data) && data[at] == 0xff; {
		marker, length := data[at+1], int(binary.BigEndian.Uint16(data[at+2:]))
		end := at + 2 + length
		if marker == 0xda || length < 2 || end > len(data) { // the picture itself starts
			return 1
		}
		if part, ok := bytes.CutPrefix(data[at+4:end], []byte("Exif\x00\x00")); marker == 0xe1 && ok {
			return orientationIn(part)
		}
		at = end
	}
	return 1
}

// orientationIn reads the first directory of the TIFF structure that EXIF is.
func orientationIn(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(tiff[:2]) == "II" {
		order = binary.LittleEndian
	}
	at := int(order.Uint32(tiff[4:]))
	if at < 0 || at+2 > len(tiff) {
		return 1
	}
	count := int(order.Uint16(tiff[at:]))
	for entry := at + 2; count > 0 && entry+12 <= len(tiff); entry, count = entry+12, count-1 {
		if order.Uint16(tiff[entry:]) == 0x0112 {
			if value := int(order.Uint16(tiff[entry+8:])); value >= 1 && value <= 8 {
				return value
			}
			return 1
		}
	}
	return 1
}
