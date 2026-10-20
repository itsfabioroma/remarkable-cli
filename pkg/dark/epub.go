package dark

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path"
	"strings"
)

// epubCSS forces light-on-dark; !important beats the book's own styles
const epubCSS = `<style type="text/css">
html, body, body * { background-color: #000000 !important; color: #ffffff !important; border-color: #ffffff !important; }
a, a * { color: #ffffff !important; }
</style>
`

// InvertEPUB writes a copy of the EPUB in r (size bytes) with a dark
// stylesheet injected into every XHTML/HTML document. Text stays reflowable.
func InvertEPUB(r io.ReaderAt, size int64, out io.Writer) error {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)

	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}

		switch strings.ToLower(path.Ext(f.Name)) {
		case ".xhtml", ".html", ".htm":
			data = injectStyle(data)
		}

		// mimetype must stay first and uncompressed (OCF spec)
		hdr := f.FileHeader
		if f.Name == "mimetype" {
			hdr.Method = zip.Store
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: hdr.Name, Method: hdr.Method, Modified: hdr.Modified})
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	return zw.Close()
}

// InvertEPUBFile is InvertEPUB over file paths
func InvertEPUBFile(inPath, outPath string) error {
	data, err := os.ReadFile(inPath)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := InvertEPUB(bytes.NewReader(data), int64(len(data)), &buf); err != nil {
		return err
	}
	return os.WriteFile(outPath, buf.Bytes(), 0o644)
}

// injectStyle puts epubCSS last in <head> so it wins the cascade
func injectStyle(doc []byte) []byte {
	lower := bytes.ToLower(doc)
	if i := bytes.LastIndex(lower, []byte("</head>")); i >= 0 {
		return append(doc[:i:i], append([]byte(epubCSS), doc[i:]...)...)
	}
	if i := bytes.Index(lower, []byte("<body")); i >= 0 {
		return append(doc[:i:i], append([]byte("<head>"+epubCSS+"</head>"), doc[i:]...)...)
	}
	return doc
}
