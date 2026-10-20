package cmd

import (
	"fmt"
	"io"
	"math"

	"github.com/itsfabioroma/remarkable-cli/pkg/encoding/rm"
	"github.com/itsfabioroma/remarkable-cli/pkg/model"
	"github.com/spf13/cobra"
)

var (
	strokesPage   int
	strokesPoints bool
)

var strokesCmd = &cobra.Command{
	Use:   "strokes <notebook>",
	Short: "Read every stroke on a page natively (layers, tools, colours, points)",
	Long: `Decodes a notebook page's v6 .rm file and prints its layers and strokes as JSON:
tool, colour, ARGB, thickness, bounding box and (with --points) every point as
[x, y, speed, width, direction, pressure] in device units (x=0 at page centre).`,
	Example: `  remarkable strokes Main --page 3
  remarkable strokes Main --page 3 --points`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		sshT, err := getSSH()
		if err != nil {
			return err
		}
		defer sshT.Close()

		doc, err := findDoc(sshT, args[0])
		if err != nil {
			return err
		}
		content, _, err := readContent(sshT, doc.ID)
		if err != nil {
			return err
		}
		pageIDs := content.PageIDs()
		if len(pageIDs) == 0 {
			return fmt.Errorf("notebook has no pages")
		}
		idx := len(pageIDs) - 1
		if strokesPage > 0 {
			idx = strokesPage - 1
		}
		if idx < 0 || idx >= len(pageIDs) {
			return fmt.Errorf("page %d does not exist (notebook has %d pages)", strokesPage, len(pageIDs))
		}

		rc, err := sshT.ReadFile(doc.ID, pageIDs[idx]+".rm")
		if err != nil {
			return err
		}
		data, _ := io.ReadAll(rc)
		rc.Close()

		f, err := rm.Decode(data)
		if err != nil {
			return err
		}
		out := describePage(f, strokesPoints)
		out["id"], out["name"], out["page"], out["pageId"] = doc.ID, doc.Name, idx+1, pageIDs[idx]
		output(out)
		return nil
	},
}

// describePage turns a decoded page into agent-friendly JSON
func describePage(f *rm.File, withPoints bool) map[string]any {
	var paper any
	unknown := 0
	for _, b := range f.Blocks {
		switch x := b.(type) {
		case *rm.SceneInfoBlock:
			if x.PaperSize != nil {
				paper = []uint32{x.PaperSize.A, x.PaperSize.B}
			}
		case *rm.RawBlock:
			unknown++
		}
	}

	var layers []map[string]any
	total := 0
	for _, l := range f.Layers() {
		var lines []map[string]any
		for _, it := range f.Items(l.NodeID) {
			lv, ok := it.Value.(*rm.LineValue)
			if !ok {
				continue
			}
			lines = append(lines, describeLine(f, it, lv, withPoints))
		}
		total += len(lines)
		layers = append(layers, map[string]any{
			"id": l.NodeID.String(), "label": l.Label, "strokes": lines,
		})
	}
	return map[string]any{
		"paperSize":     paper,
		"layers":        layers,
		"strokeCount":   total,
		"unknownBlocks": unknown,
	}
}

func describeLine(f *rm.File, it *rm.SceneItemBlock, lv *rm.LineValue, withPoints bool) map[string]any {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range lv.Points {
		minX, maxX = math.Min(minX, float64(p.X)), math.Max(maxX, float64(p.X))
		minY, maxY = math.Min(minY, float64(p.Y)), math.Max(maxY, float64(p.Y))
	}
	m := map[string]any{
		"id":        it.ItemID.String(),
		"tool":      rm.ToolNames[model.PenType(lv.Tool)],
		"toolId":    lv.Tool,
		"color":     rm.ColorNames[model.PenColor(lv.Color)],
		"colorId":   lv.Color,
		"thickness": lv.ThicknessScale,
		"nPoints":   len(lv.Points),
	}
	if len(lv.Points) > 0 {
		m["bbox"] = []float64{minX, minY, maxX - minX, maxY - minY}
	}
	if lv.ARGB != nil {
		m["argb"] = fmt.Sprintf("#%08x", *lv.ARGB)
	}
	if u, ok := f.AuthorUUID(it.ItemID.Part1); ok {
		m["author"] = u.String()
	}
	if withPoints {
		pts := make([][6]float64, len(lv.Points))
		for i, p := range lv.Points {
			pts[i] = [6]float64{float64(p.X), float64(p.Y),
				float64(p.Speed) / 4, float64(p.Width) / 4,
				float64(p.Direction) * 2 * math.Pi / 255, float64(p.Pressure) / 255}
		}
		m["points"] = pts
	}
	return m
}

func init() {
	strokesCmd.Flags().IntVar(&strokesPage, "page", 0, "page number (1-indexed, 0=last)")
	strokesCmd.Flags().BoolVar(&strokesPoints, "points", false, "include every point [x,y,speed,width,direction,pressure]")
	rootCmd.AddCommand(strokesCmd)
}
