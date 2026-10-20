package dark

import (
	"bytes"
	"fmt"
	"io"
)

// Page size in points: 3:4 like the Paper Pro panel (1620x2160 @ 229 ppi)
const (
	pageW = 509.4
	pageH = 679.2
)

// BlackPDF writes a PDF of n solid-black pages. Uploaded as a document it
// acts as a dark notebook: every pen works on PDFs and white/colour ink
// shows on black. Custom templates would be the native route, but the
// tablet only lets Connect subscribers apply them.
func BlackPDF(n int, w io.Writer) error {
	if n < 1 {
		return fmt.Errorf("need at least one page, got %d", n)
	}

	var buf bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}

	// 1 catalog, 2 page tree, 3 shared content stream, 4.. pages
	buf.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")

	kids := new(bytes.Buffer)
	for i := 0; i < n; i++ {
		fmt.Fprintf(kids, "%d 0 R ", 4+i)
	}
	obj(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [ %s] >>", n, kids))

	content := fmt.Sprintf("0 g 0 0 %.1f %.1f re f", pageW, pageH)
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))

	for i := 0; i < n; i++ {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.1f %.1f] /Contents 3 0 R /Resources << >> >>", pageW, pageH))
	}

	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)

	_, err := w.Write(buf.Bytes())
	return err
}
