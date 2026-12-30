package packed

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"runtime"
	"strings"
	"testing"
)

func file(t *testing.T, parts ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	packed := zip.NewWriter(&out)
	for i := 0; i < len(parts); i += 2 {
		part, err := packed.Create(parts[i])
		if err == nil {
			_, err = part.Write([]byte(parts[i+1]))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := packed.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// buffers is how often memory is taken for each buffer.
var buffers uint64 = 1

func TestCheck(t *testing.T) {
	lying := file(t, "word/document.xml", strings.Repeat("a", 60_000_000))
	// The directory at the end says how large each part is. Here it says 10 bytes.
	at := bytes.LastIndex(lying, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint32(lying[at+24:], 10)

	deep := "<a>" + strings.Repeat("<a>", 5_000_000)
	for name, one := range map[string]struct {
		data []byte
		kind Kind
		err  error
	}{
		"Excel":                   {file(t, "xl/workbook.xml", "<a/>"), Excel, nil},
		"Word":                    {file(t, "/Word/document.xml", "<a/>"), Word, nil},
		"Word with a sheet":       {file(t, "word/document.xml", "<a/>", "word/embeddings/sheet.xlsx", "PK"), Word, nil},
		"neither":                 {file(t, "readme.txt", "xl/"), Other, nil},
		"a picture":               {file(t, "word/media/one.png", "\x89PNG<<<<<<"+strings.Repeat("<a>", 1000)), Word, nil},
		"many parts side by side": {file(t, "xl/a.xml", "<a>"+strings.Repeat("<b/><c></c>", 1000)+"</a>"), Excel, nil},
		"macros":                  {file(t, "xl/VBAProject.bin", ""), Other, ErrMacros},
		"a bomb":                  {file(t, "xl/a.xml", strings.Repeat("a", 30_000_000), "xl/b.xml", strings.Repeat("a", 30_000_000)), Other, ErrTooMuch},
		"a lie about its size":    {lying, Other, ErrDamaged},
		"too deep":                {file(t, "xl/a.xml", deep), Other, ErrTooMuch},
		"too deep, any name":      {file(t, "xl/a.bin", "text"+deep), Other, ErrTooMuch},
		"too deep, old letters":   {file(t, "xl/a.xml", `<?xml version="1.0" encoding="ISO-8859-1"?>`+deep), Other, ErrTooMuch},
		"strange letters":         {file(t, "xl/a.xml", `<?xml version="1.0" encoding="utf-16"?>`+deep), Other, ErrDamaged},
		"cut off":                 {file(t, "xl/a.xml", "<a/>")[:40], Other, ErrDamaged},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		kind, err := Check(t.Context(), one.data)
		runtime.ReadMemStats(&after)
		if kind != one.kind || !errors.Is(err, one.err) {
			t.Errorf("%s: %d, %v", name, kind, err)
		}
		if used := after.TotalAlloc - before.TotalAlloc; used > buffers*3*Most {
			t.Errorf("%s took %d bytes", name, used)
		}
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := Check(stopped, file(t, "xl/a.xml", "")); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v after the request was gone", err)
	}
}
