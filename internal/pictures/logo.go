package pictures

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
)

const (
	// LogoSide is the longest side of a logo that is taken, and logoSide of the one that is kept.
	LogoSide    = 2000
	logoSide    = 600
	logoQuality = 90
)

// Logo draws a PNG or a JPEG again, so that nothing hidden in it is kept, and returns it with its type. A PNG stays one
// because it can be see-through.
func Logo(data []byte) (kind string, logo []byte, err error) {
	defer func() {
		if crash := recover(); crash != nil {
			err = fmt.Errorf("%w: %v", ErrUnreadable, crash)
		}
	}()
	f, isPNG := jpegFormat, bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	if isPNG {
		f = pngFormat
	} else if !bytes.HasPrefix(data, []byte("\xff\xd8\xff")) {
		return "", nil, ErrUnreadable
	}
	config, err := f.config(data)
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		return "", nil, errors.Join(ErrUnreadable, err)
	}
	if max(config.Width, config.Height) > LogoSide {
		return "", nil, ErrTooLarge
	}
	source, err := f.decode(data)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	drawn := scaled(upright(source, orientation(data)), logoSide)
	var out bytes.Buffer
	if isPNG {
		kind, err = "image/png", png.Encode(&out, drawn)
	} else {
		kind, err = "image/jpeg", jpeg.Encode(&out, drawn, &jpeg.Options{Quality: logoQuality})
	}
	return kind, out.Bytes(), err
}
