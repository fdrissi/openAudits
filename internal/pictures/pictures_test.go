package pictures_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"testing"

	"audit/internal/pictures"
	"audit/internal/testkit"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func asPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var body bytes.Buffer
	if err := png.Encode(&body, img); err != nil {
		t.Fatal(err)
	}
	return body.Bytes()
}

func near(a color.Color, b color.RGBA) bool {
	r, g, bl, _ := a.RGBA()
	far := func(x uint32, y uint8) bool { d := int(x>>8) - int(y); return d > 40 || d < -40 }
	return !far(r, b.R) && !far(g, b.G) && !far(bl, b.B)
}

func TestMake(t *testing.T) {
	const w, h = 480, 320
	red, green, blue, yellow := testkit.Red, testkit.Green, testkit.Blue, testkit.Yellow
	photo := testkit.JPEG(t, w, h)
	see := image.NewNRGBA(image.Rect(0, 0, w, h)) // see-through, so white
	white := color.RGBA{255, 255, 255, 255}
	for _, tt := range []struct {
		name          string
		data          []byte
		width, height int
		// The quarters of the result: left top, right top, left bottom, right bottom.
		want [4]color.RGBA
	}{
		{"JPEG", photo, w, h, [4]color.RGBA{red, green, blue, yellow}},
		{"PNG", asPNG(t, testkit.Quarters(w, h)), w, h, [4]color.RGBA{red, green, blue, yellow}},
		{"PNG that is see-through", asPNG(t, see), w, h, [4]color.RGBA{white, white, white, white}},
		{"WebP", read(t, "quarters.webp"), w, h, [4]color.RGBA{red, green, blue, yellow}},
		{"HEIC, held upright", read(t, "turned.heic"), h, w, [4]color.RGBA{blue, red, yellow, green}},
		{"orientation 1", testkit.WithExif(photo, 1), w, h, [4]color.RGBA{red, green, blue, yellow}},
		{"orientation 2", testkit.WithExif(photo, 2), w, h, [4]color.RGBA{green, red, yellow, blue}},
		{"orientation 3", testkit.WithExif(photo, 3), w, h, [4]color.RGBA{yellow, blue, green, red}},
		{"orientation 4", testkit.WithExif(photo, 4), w, h, [4]color.RGBA{blue, yellow, red, green}},
		{"orientation 5", testkit.WithExif(photo, 5), h, w, [4]color.RGBA{red, blue, green, yellow}},
		{"orientation 6", testkit.WithExif(photo, 6), h, w, [4]color.RGBA{blue, red, yellow, green}},
		{"orientation 7", testkit.WithExif(photo, 7), h, w, [4]color.RGBA{yellow, green, blue, red}},
		{"orientation 8", testkit.WithExif(photo, 8), h, w, [4]color.RGBA{green, yellow, red, blue}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pictures.Make(tt.data)
			if err != nil {
				t.Fatal(err)
			}
			if got.Width != tt.width || got.Height != tt.height || len(got.Copies) != 3 {
				t.Fatalf("got %dx%d, %d copies", got.Width, got.Height, len(got.Copies))
			}
			for _, c := range got.Copies {
				if bytes.Contains(c.Body, []byte("Exif")) || bytes.Contains(c.Body, []byte("\xff\xe1")) || bytes.Contains(c.Body, []byte("ICC_PROFILE")) {
					t.Errorf("%s still has metadata", c.Name)
				}
				img, err := jpeg.Decode(bytes.NewReader(c.Body))
				if err != nil {
					t.Fatal(err)
				}
				x, y := img.Bounds().Dx(), img.Bounds().Dy()
				for i, at := range []image.Point{{x / 4, y / 4}, {x * 3 / 4, y / 4}, {x / 4, y * 3 / 4}, {x * 3 / 4, y * 3 / 4}} {
					if !near(img.At(at.X, at.Y), tt.want[i]) {
						t.Errorf("%s, quarter %d is %v, want %v", c.Name, i, img.At(at.X, at.Y), tt.want[i])
					}
				}
			}
		})
	}
}

func TestSizesOfCopies(t *testing.T) {
	got, err := pictures.Make(testkit.JPEG(t, 2400, 1200))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]image.Point{pictures.Full: {2400, 1200}, pictures.Report: {1600, 800}, pictures.Thumb: {320, 160}}
	for _, c := range got.Copies {
		config, err := jpeg.DecodeConfig(bytes.NewReader(c.Body))
		if err != nil || (image.Point{X: config.Width, Y: config.Height}) != want[c.Name] {
			t.Errorf("%s is %dx%d, want %v, %v", c.Name, config.Width, config.Height, want[c.Name], err)
		}
	}
	// A line of one point high stays a picture.
	if _, err := pictures.Make(testkit.JPEG(t, 4000, 2)); err != nil {
		t.Error(err)
	}
}

// hugePNG is a small file whose header claims many pixels.
func hugePNG(t *testing.T, width, height uint32) []byte {
	data := asPNG(t, image.NewRGBA(image.Rect(0, 0, 1, 1)))
	binary.BigEndian.PutUint32(data[16:], width)
	binary.BigEndian.PutUint32(data[20:], height)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

// lyingHEIC says in one box that it has 400 million pixels, and in another how many it has.
func lyingHEIC(t *testing.T) []byte {
	data := read(t, "turned.heic")
	at := bytes.Index(data, []byte("ispe"))
	binary.BigEndian.PutUint32(data[at+8:], 20_000)
	binary.BigEndian.PutUint32(data[at+12:], 20_000)
	return data
}

func TestRefused(t *testing.T) {
	photo := testkit.JPEG(t, 64, 64)
	for _, tt := range []struct {
		name string
		data []byte
		want error
	}{
		{"nothing", nil, pictures.ErrUnreadable},
		{"text", []byte("This is a text file with the name of a photo."), pictures.ErrUnreadable},
		{"GIF", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), pictures.ErrUnreadable},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), pictures.ErrUnreadable},
		{"half a JPEG", photo[:len(photo)/2], pictures.ErrUnreadable},
		{"the start of a HEIC", read(t, "turned.heic")[:40], pictures.ErrUnreadable},
		{"a small file that claims 3,600 million pixels", hugePNG(t, 60_000, 60_000), pictures.ErrTooLarge},
		{"one pixel more than allowed", hugePNG(t, pictures.MaxPixels+1, 1), pictures.ErrTooLarge},
		{"a HEIC of 32 KB with 56 million pixels", read(t, "large.heic"), pictures.ErrTooLarge},
		{"a HEIC that claims 400 million pixels", lyingHEIC(t), pictures.ErrUnreadable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := pictures.Make(tt.data); !errors.Is(err, tt.want) {
				t.Errorf("got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestLogo(t *testing.T) {
	seeThrough := image.NewNRGBA(image.Rect(0, 0, 1200, 400))
	kind, logo, err := pictures.Logo(append(asPNG(t, seeThrough), "a note after the picture"...))
	if err != nil || kind != "image/png" {
		t.Fatal(kind, err)
	}
	drawn, err := png.Decode(bytes.NewReader(logo))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, alpha := drawn.At(5, 5).RGBA(); drawn.Bounds() != image.Rect(0, 0, 600, 200) || alpha != 0 {
		t.Errorf("got %v with alpha %d", drawn.Bounds(), alpha)
	}
	if bytes.Contains(logo, []byte("a note")) {
		t.Error("what was hidden in the file is still there")
	}

	turned := testkit.WithExif(testkit.JPEG(t, 80, 40), 6)
	kind, logo, err = pictures.Logo(turned)
	if err != nil || kind != "image/jpeg" || bytes.Contains(logo, []byte("Exif")) {
		t.Fatalf("got %s, %v", kind, err)
	}
	if config, err := jpeg.DecodeConfig(bytes.NewReader(logo)); err != nil || config.Width != 40 || config.Height != 80 {
		t.Errorf("got %d by %d, %v", config.Width, config.Height, err)
	}

	for _, tt := range []struct {
		name string
		data []byte
		want error
	}{
		{"nothing", nil, pictures.ErrUnreadable},
		{"SVG", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), pictures.ErrUnreadable},
		{"HTML", []byte(`<!doctype html><script>alert(1)</script>`), pictures.ErrUnreadable},
		{"HTML after the first bytes of a PNG", []byte("\x89PNG\r\n\x1a\n<script>alert(1)</script>"), pictures.ErrUnreadable},
		{"a HEIC", read(t, "turned.heic"), pictures.ErrUnreadable},
		{"half a JPEG", turned[:len(turned)/2], pictures.ErrUnreadable},
		{"one pixel more than allowed", hugePNG(t, 1, pictures.LogoSide+1), pictures.ErrTooLarge},
		{"a small file that claims 3,600 million pixels", hugePNG(t, 60_000, 60_000), pictures.ErrTooLarge},
	} {
		if _, _, err := pictures.Logo(tt.data); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, err, tt.want)
		}
	}
}

// The left half of what is drawn is red, and nothing is in the right half.
func TestMarked(t *testing.T) {
	photo := testkit.JPEG(t, 80, 40)
	plain, err := jpeg.Decode(bytes.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []image.Point{{80, 40}, {40, 20}} {
		drawn := image.NewNRGBA(image.Rectangle{Max: size})
		for y := range size.Y {
			for x := range size.X / 2 {
				drawn.Set(x, y, color.RGBA{200, 0, 0, 255})
			}
		}
		out, err := pictures.Marked(photo, asPNG(t, drawn))
		if err != nil {
			t.Fatal(err)
		}
		got, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil || got.Bounds().Size() != plain.Bounds().Size() {
			t.Fatalf("drawn at %v: %v, %v", size, got.Bounds(), err)
		}
		if at := got.At(10, 20); !near(at, color.RGBA{200, 0, 0, 255}) {
			t.Errorf("drawn at %v: got %v where it is red", size, at)
		}
		if at := got.At(70, 20); !near(at, color.RGBAModel.Convert(plain.At(70, 20)).(color.RGBA)) {
			t.Errorf("drawn at %v: got %v where nothing is drawn", size, at)
		}
	}
	if _, err := pictures.Marked(photo, []byte("no picture")); err == nil {
		t.Error("took something that is no picture")
	}
}
