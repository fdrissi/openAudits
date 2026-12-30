package files

import (
	"archive/zip"
	"bytes"
	"path"
	"strings"
	"unicode/utf8"
)

// documentType says which of the documents that can be added this is. Its name and its content have to agree.
func documentType(name string, data []byte) (string, bool) {
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		return "application/pdf", bytes.HasPrefix(data, []byte("%PDF-"))
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document", holds(data, "word/document.xml")
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", holds(data, "xl/workbook.xml")
	case ".doc":
		return "application/msword", isOldOffice(data)
	case ".xls":
		return "application/vnd.ms-excel", isOldOffice(data)
	case ".csv":
		return "text/csv; charset=utf-8", isText(data)
	case ".txt":
		return "text/plain; charset=utf-8", isText(data)
	}
	return "", false
}

// holds looks for a part in an Office file, which is a zip. Nothing is unpacked, and no macros are let in.
func holds(data []byte, part string) bool {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	found := false
	for _, f := range archive.File {
		if strings.HasSuffix(f.Name, "vbaProject.bin") {
			return false
		}
		found = found || f.Name == part
	}
	return found
}

func isOldOffice(data []byte) bool {
	return bytes.HasPrefix(data, []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"))
}

// isText takes UTF-8 and what older spreadsheets write, one byte for each letter. Neither has control characters.
func isText(data []byte) bool {
	return !bytes.ContainsFunc(data, func(r rune) bool {
		return r < ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\f' && r != utf8.RuneError
	})
}
