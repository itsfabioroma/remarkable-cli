package cmd

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/itsfabioroma/remarkable-cli/pkg/encoding/rm"
	"github.com/itsfabioroma/remarkable-cli/pkg/model"
	"github.com/itsfabioroma/remarkable-cli/pkg/render"
	"github.com/spf13/cobra"
)

var (
	writeText    string
	writePage    int
	writeNewPage bool
	writeHand    bool
	writeTool    string
	writeColor   string
	writeSize    float64
)

var writeCmd = &cobra.Command{
	Use:   "write <notebook>",
	Short: "Write text as pen strokes on a notebook page",
	Long: `Writes text onto a notebook page as pen strokes. Auto-scales to fit and wraps long lines.

When writing to an existing page, appends below existing content. Use --new-page to add a fresh page.`,
	Example: `  remarkable write "NB" --text "Hello"
  remarkable write "NB" --text "More" --new-page
  remarkable write "NB" --text "Page 2" --page 2
  remarkable write "NB" --text "Dear diary" --hand --tool ballpoint --color blue`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if writeText == "" {
			return fmt.Errorf("--text is required")
		}

		sshT, err := getSSH()
		if err != nil {
			return err
		}
		defer sshT.Close()

		// find the notebook
		doc, err := findDoc(sshT, args[0])
		if err != nil {
			return err
		}

		// read .content for page list
		content, rawContent, err := readContent(sshT, doc.ID)
		if err != nil {
			return err
		}
		pageIDs := content.PageIDs()

		author, err := resolveAuthor(sshT, "")
		if err != nil {
			return err
		}

		// determine target page
		var targetPageID string
		var existingRMData []byte
		newPage := writeNewPage || len(pageIDs) == 0

		switch {
		case newPage:
			targetPageID = uuid.New().String()
		case writePage > 0:
			idx := writePage - 1
			if idx < 0 || idx >= len(pageIDs) {
				return fmt.Errorf("page %d does not exist (notebook has %d pages)", writePage, len(pageIDs))
			}
			targetPageID = pageIDs[idx]
		default:
			targetPageID = pageIDs[len(pageIDs)-1]
		}
		if !newPage {
			rc, err := sshT.ReadFile(doc.ID, targetPageID+".rm")
			if err == nil {
				existingRMData, _ = io.ReadAll(rc)
				rc.Close()
			}
		}

		// find where to start text vertically
		startY := float32(200)
		if len(existingRMData) > 0 {
			if bottomY := findBottomY(existingRMData); bottomY > 100 {
				startY = bottomY + 60 // gap below existing content
			}
		}

		var textLines []rm.Line
		var handPaths [][]rm.Vec
		if writeHand {
			// handwriting: natural layout, every stroke through the pen model
			margin := 130.0
			w := float64(rm.PaperPro.A)
			handPaths, _ = render.Handwrite(writeText, render.HandOptions{
				Left: -w/2 + margin, Top: float64(startY), Width: w - 2*margin,
				Seed: int64(len(writeText)) * 31,
			})
			if len(handPaths) == 0 {
				return fmt.Errorf("text produced no strokes")
			}
		} else {
			// render text with auto-scaling and word wrapping
			textLines, _ = render.RenderTextAutoScale(writeText, startY,
				model.PenFineliner2, model.ColorBlack, 2.0)
			if len(textLines) == 0 {
				return fmt.Errorf("text produced no strokes")
			}
		}

		// load the page (or create one exactly like the device does) and
		// append the strokes as this tablet's author with proper CRDT links
		var page *rm.File
		if len(existingRMData) > 0 {
			if page, err = rm.Decode(existingRMData); err != nil {
				return fmt.Errorf("cannot parse page: %w", err)
			}
		} else {
			paper := rm.PaperPro
			if len(pageIDs) > 0 {
				if f := loadPage(sshT, doc.ID, pageIDs[len(pageIDs)-1]); f != nil {
					paper = f.PaperSize()
				}
			}
			page = rm.NewPage(author, paper)
		}
		ed := page.NewEditor(author)
		layer := page.CurrentLayer()
		if writeHand {
			pen, err := toPen(drawPenSpec{Tool: writeTool, Color: writeColor, Size: writeSize}, nil)
			if err != nil {
				return err
			}
			for i, path := range handPaths {
				pen.Seed = int64(i + 1)
				if _, err := ed.AddLine(layer, pen.Stroke(path)); err != nil {
					return err
				}
			}
		}
		for _, l := range textLines {
			lv := &rm.LineValue{
				Tool:           uint32(l.Tool),
				Color:          uint32(l.Color),
				ThicknessScale: l.ThicknessScale,
				Points:         l.Points,
				Timestamp:      rm.CrdtId{Part1: 0, Part2: 1},
			}
			if _, err := ed.AddLine(layer, lv); err != nil {
				return err
			}
		}
		rmData := page.Encode()

		// write to device atomically
		dir := filepath.Join("/home/root/.local/share/remarkable/xochitl", doc.ID)
		rmPath := filepath.Join(dir, targetPageID+".rm")
		sshT.RunCommand(fmt.Sprintf("mkdir -p %q", dir))
		if err := sshT.WriteRawFile(rmPath+".tmp", rmData); err != nil {
			return err
		}
		if _, err := sshT.RunCommand(fmt.Sprintf("mv -f %q %q", rmPath+".tmp", rmPath)); err != nil {
			return err
		}
		if newPage {
			if err := addPageToContentAtEnd(sshT, doc.ID, rawContent, targetPageID); err != nil {
				return err
			}
			pageIDs = append(pageIDs, targetPageID)
		}

		sshT.RestartUI()

		pageNum := len(pageIDs)
		if writePage > 0 {
			pageNum = writePage
		}

		output(map[string]any{
			"id":      doc.ID,
			"name":    doc.Name,
			"pageId":  targetPageID,
			"page":    pageNum,
			"text":    writeText,
			"strokes": len(textLines) + len(handPaths),
			"bytes":   len(rmData),
			"newPage": newPage,
			"author":  author.String(),
			"status":  "written",
		})
		return nil
	},
}

// findBottomY scans an .rm file and returns the lowest Y coordinate of any stroke
func findBottomY(rmData []byte) float32 {
	blocks, err := rm.ParseBlocks(rmData)
	if err != nil {
		return 0
	}

	maxY := float32(0)
	for _, b := range blocks {
		if b.Type == rm.BlockSceneLineItem {
			if ld, ok := b.Data.(*rm.SceneLineData); ok {
				for _, p := range ld.Line.Points {
					if p.Y > maxY {
						maxY = p.Y
					}
				}
			}
		}
	}
	return maxY
}

// addPageToContentAtEnd adds a new page at the END of the notebook
func addPageToContentAtEnd(sshT sshWriter, docID string, rawContent []byte, newPageID string) error {
	return insertPageNative(sshT, docID, rawContent, newPageID, "Blank", 0)
}

type sshWriter interface {
	RunCommand(string) (string, error)
	WriteRawFile(string, []byte) error
}

func init() {
	writeCmd.Flags().StringVar(&writeText, "text", "", "text to write (required)")
	writeCmd.Flags().IntVar(&writePage, "page", 0, "page number (1-indexed, 0=last)")
	writeCmd.Flags().BoolVar(&writeNewPage, "new-page", false, "create a new page")
	writeCmd.Flags().BoolVar(&writeHand, "hand", false, "write in natural handwriting through the native pen model")
	writeCmd.Flags().StringVar(&writeTool, "tool", "ballpoint", "pen for --hand (ballpoint, fineliner, pencil, marker, calligraphy, ...)")
	writeCmd.Flags().StringVar(&writeColor, "color", "black", "colour for --hand (name or #RRGGBB)")
	writeCmd.Flags().Float64Var(&writeSize, "size", 2, "pen size for --hand: 1 thin, 2 medium, 3 thick")
	writeCmd.MarkFlagRequired("text")
	rootCmd.AddCommand(writeCmd)
}
