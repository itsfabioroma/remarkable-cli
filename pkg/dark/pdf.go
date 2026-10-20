// Package dark makes documents readable white-on-black on the tablet.
package dark

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

// gsName is the ExtGState resource the overlay uses; prefixed so it
// cannot collide with names already in the page's resources
const gsName = "RMDarkDiff"

// InvertPDF writes a copy of in where every page is colour-inverted.
//
// Each page gets a white full-page rect painted on top with blend mode
// Difference (|white - backdrop|), so black text turns white on black.
// The original content stays vector: text remains selectable, searchable
// and highlightable on the device (pdfium honours blend modes).
func InvertPDF(in io.ReadSeeker, out io.Writer) error {
	c := context.Background()
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed

	ctx, err := api.ReadContext(c, in, conf)
	if err != nil {
		return fmt.Errorf("read pdf: %w", err)
	}
	if err := ctx.EnsurePageCount(); err != nil {
		return fmt.Errorf("count pages: %w", err)
	}

	// one shared graphics state for all pages
	gs := types.Dict{
		"Type": types.Name("ExtGState"),
		"BM":   types.Name("Difference"),
		"ca":   types.Float(1),
		"CA":   types.Float(1),
	}
	gsRef, err := ctx.IndRefForNewObject(gs)
	if err != nil {
		return err
	}

	for p := 1; p <= ctx.PageCount; p++ {
		if err := invertPage(c, ctx, p, *gsRef); err != nil {
			return fmt.Errorf("page %d: %w", p, err)
		}
	}

	return api.WriteContext(c, ctx, out)
}

// InvertPDFFile is InvertPDF over file paths
func InvertPDFFile(inPath, outPath string) error {
	in, err := os.Open(inPath)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(outPath)
	if err != nil {
		return err
	}
	if err := InvertPDF(in, out); err != nil {
		out.Close()
		os.Remove(outPath)
		return err
	}
	return out.Close()
}

func invertPage(c context.Context, ctx *model.Context, p int, gsRef types.IndirectRef) error {
	pageDict, _, inh, err := ctx.PageDict(c, p, false)
	if err != nil {
		return err
	}

	// page's own Resources: a copy of the effective (possibly inherited) dict
	res := types.Dict{}
	if inh != nil && inh.Resources != nil {
		res = inh.Resources.Clone().(types.Dict)
	}
	ext := types.Dict{}
	if obj, ok := res.Find("ExtGState"); ok {
		d, err := ctx.DereferenceDict(obj)
		if err != nil {
			return err
		}
		if d != nil {
			ext = d.Clone().(types.Dict)
		}
	}
	ext[gsName] = gsRef
	res["ExtGState"] = ext
	pageDict["Resources"] = res

	// cover the media box generously; content space is unrotated
	box := inh.MediaBox
	if box == nil {
		box = types.RectForFormat("Letter")
	}
	pad := 10.0
	rect := fmt.Sprintf("%.2f %.2f %.2f %.2f re f",
		box.LL.X-pad, box.LL.Y-pad, box.Width()+2*pad, box.Height()+2*pad)

	// opaque white backdrop first: renderers composite onto a transparent
	// canvas, and Difference against nothing just paints white. The
	// trailing "q" isolates any unbalanced state the original leaves.
	open, err := newContent(ctx, []byte("q 1 1 1 rg "+rect+" Q\nq\n"))
	if err != nil {
		return err
	}
	closeRef, err := newContent(ctx, []byte("\nQ\nq /"+gsName+" gs 1 1 1 rg "+rect+" Q\n"))
	if err != nil {
		return err
	}

	// Contents becomes [open, ...original, overlay]
	contents := types.Array{open}
	if obj, ok := pageDict.Find("Contents"); ok {
		switch o := obj.(type) {
		case types.IndirectRef:
			// may point at a stream or at an array of streams
			d, err := ctx.Dereference(o)
			if err != nil {
				return err
			}
			if a, ok := d.(types.Array); ok {
				contents = append(contents, a...)
			} else {
				contents = append(contents, o)
			}
		case types.Array:
			contents = append(contents, o...)
		default:
			return fmt.Errorf("unexpected Contents type %T", obj)
		}
	}
	contents = append(contents, closeRef)
	pageDict["Contents"] = contents
	return nil
}

func newContent(ctx *model.Context, bb []byte) (types.IndirectRef, error) {
	sd, err := ctx.NewStreamDictForBuf(bb)
	if err != nil {
		return types.IndirectRef{}, err
	}
	if err := sd.Encode(); err != nil {
		return types.IndirectRef{}, err
	}
	ref, err := ctx.IndRefForNewObject(*sd)
	if err != nil {
		return types.IndirectRef{}, err
	}
	return *ref, nil
}
