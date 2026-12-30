package seed

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
)

// allergenSheet draws a sheet with a table on a wall, as the example picture of a question.
func allergenSheet() ([]byte, error) {
	picture := image.NewRGBA(image.Rect(0, 0, 640, 480))
	fill := func(x0, y0, x1, y1 int, c color.Color) {
		draw.Draw(picture, image.Rect(x0, y0, x1, y1), image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(0, 0, 640, 480, color.RGBA{0xD9, 0xD5, 0xCC, 0xFF})
	fill(166, 36, 486, 456, color.RGBA{0xBE, 0xB9, 0xAE, 0xFF})
	fill(160, 28, 480, 448, color.White)
	fill(160, 28, 480, 76, color.RGBA{0x1F, 0x3A, 0x5F, 0xFF})
	fill(180, 46, 340, 58, color.White)
	ink, line := color.RGBA{0x56, 0x60, 0x6E, 0xFF}, color.RGBA{0xC9, 0xCF, 0xD6, 0xFF}
	for row := range 11 {
		y := 96 + row*31
		fill(180, y+30, 460, y+31, line)
		fill(180, y+11, 230+(row*37)%50, y+18, ink)
		for column := range 5 {
			x := 300 + column*33
			fill(x-7, y, x-6, y+31, line)
			if (row*3+column*5)%4 == 0 {
				fill(x+4, y+9, x+16, y+21, ink)
			}
		}
	}
	var out bytes.Buffer
	err := png.Encode(&out, picture)
	return out.Bytes(), err
}
