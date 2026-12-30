package validation

import (
	"image/color"
	"math"
	"regexp"
	"strconv"
)

var (
	hexColour = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	white     = color.RGBA{0xff, 0xff, 0xff, 0xff}
	ink       = color.RGBA{0x1b, 0x24, 0x30, 0xff}
)

// ColourProblem says why a colour cannot be the one of a company. Text on it is white, or ink where white is hard to
// read. web/src/theme.ts holds the same rule, and the cases in testdata keep the two equal.
func ColourProblem(colour string) string {
	if !hexColour.MatchString(colour) {
		return "Use a hex colour, like #1F3A5F."
	}
	n, _ := strconv.ParseUint(colour[1:], 16, 32)
	brand := color.RGBA{uint8(n >> 16), uint8(n >> 8), uint8(n), 0xff}
	if contrast(white, brand) < 4.5 && contrast(ink, brand) < 4.5 {
		return "Text on this colour is hard to read. Choose a darker or a lighter one."
	}
	return ""
}

// contrast is the one of WCAG 2, from 1 to 21.
func contrast(a, b color.RGBA) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func luminance(c color.RGBA) float64 {
	light := func(v uint8) float64 {
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*light(c.R) + 0.7152*light(c.G) + 0.0722*light(c.B)
}
