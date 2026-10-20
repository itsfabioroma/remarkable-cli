package dark

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

func TestBlackPDFParses(t *testing.T) {
	var buf bytes.Buffer
	if err := BlackPDF(3, &buf); err != nil {
		t.Fatal(err)
	}
	ctx, err := api.ReadContext(context.Background(), bytes.NewReader(buf.Bytes()), nil)
	if err != nil {
		t.Fatalf("pdfcpu rejects BlackPDF output: %v", err)
	}
	if err := ctx.EnsurePageCount(); err != nil {
		t.Fatal(err)
	}
	if ctx.PageCount != 3 {
		t.Fatalf("pages = %d, want 3", ctx.PageCount)
	}
}

func TestInvertPDF(t *testing.T) {
	var src, out bytes.Buffer
	if err := BlackPDF(2, &src); err != nil {
		t.Fatal(err)
	}
	if err := InvertPDF(bytes.NewReader(src.Bytes()), &out); err != nil {
		t.Fatal(err)
	}

	ctx, err := api.ReadContext(context.Background(), bytes.NewReader(out.Bytes()), nil)
	if err != nil {
		t.Fatalf("inverted pdf unreadable: %v", err)
	}
	ctx.EnsurePageCount()
	if ctx.PageCount != 2 {
		t.Fatalf("pages = %d, want 2", ctx.PageCount)
	}

	// every page: backdrop + original + overlay, overlay uses our gs
	for p := 1; p <= 2; p++ {
		d, _, _, err := ctx.PageDict(context.Background(), p, false)
		if err != nil {
			t.Fatal(err)
		}
		bb, err := ctx.PageContent(d, p)
		if err != nil {
			t.Fatal(err)
		}
		c := string(bb)
		if !strings.HasPrefix(strings.TrimSpace(c), "q 1 1 1 rg") {
			t.Errorf("page %d: no white backdrop first: %.60q", p, c)
		}
		if !strings.Contains(c, "/"+gsName+" gs") {
			t.Errorf("page %d: overlay missing", p)
		}
		res := d["Resources"].String()
		if !strings.Contains(res, gsName) {
			t.Errorf("page %d: %s not in resources: %s", p, gsName, res)
		}
	}
}

func TestInvertEPUB(t *testing.T) {
	var src bytes.Buffer
	zw := zip.NewWriter(&src)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	io.WriteString(w, "application/epub+zip")
	w, _ = zw.Create("OEBPS/ch1.xhtml")
	io.WriteString(w, `<html><head><title>x</title></HEAD><body><p>hi</p></body></html>`)
	w, _ = zw.Create("OEBPS/style.css")
	io.WriteString(w, "p { color: black }")
	zw.Close()

	var out bytes.Buffer
	if err := InvertEPUB(bytes.NewReader(src.Bytes()), int64(src.Len()), &out); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
		t.Fatalf("mimetype must be first and stored, got %s method %d", zr.File[0].Name, zr.File[0].Method)
	}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		s := string(b)
		switch f.Name {
		case "OEBPS/ch1.xhtml":
			// style lands inside head, case-insensitive match on </HEAD>
			if i, j := strings.Index(s, "#000000"), strings.Index(s, "</HEAD>"); i < 0 || i > j {
				t.Errorf("style not injected before </HEAD>: %s", s)
			}
		case "OEBPS/style.css":
			if s != "p { color: black }" {
				t.Errorf("css changed: %s", s)
			}
		}
	}
}
