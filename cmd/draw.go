package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/itsfabioroma/remarkable-cli/pkg/encoding/rm"
	"github.com/spf13/cobra"
)

var (
	drawSpec      string
	drawPage      int
	drawNewPage   bool
	drawAuthor    string
	drawNoRestart bool
	drawDryRun    string
)

// drawPenSpec selects the tool like the device toolbar does
type drawPenSpec struct {
	Tool     string  `json:"tool"`     // fineliner, ballpoint, pencil, marker, highlighter, calligraphy, shader, ...
	Color    string  `json:"color"`    // black, blue, red, ... or #RRGGBB
	Size     float64 `json:"size"`     // 1 thin, 2 medium, 3 thick
	Pressure float64 `json:"pressure"` // 0..1 hand pressure
	TiltX    float64 `json:"tiltX"`    // radians
	TiltY    float64 `json:"tiltY"`
	Left     bool    `json:"leftHanded"`
}

// drawStrokeSpec is one stroke: a freehand path, raw samples or a shape
type drawStrokeSpec struct {
	Pen *drawPenSpec `json:"pen"`

	Path    [][2]float64 `json:"path"`
	Samples []struct {
		X, Y, Pressure, TiltX, TiltY float64
	} `json:"samples"`

	Shape    string       `json:"shape"` // line, circle, ellipse, rect, polygon
	From     [2]float64   `json:"from"`
	To       [2]float64   `json:"to"`
	Center   [2]float64   `json:"center"`
	Radius   float64      `json:"radius"`
	RX       float64      `json:"rx"`
	RY       float64      `json:"ry"`
	Rotation float64      `json:"rotation"` // degrees
	X        float64      `json:"x"`
	Y        float64      `json:"y"`
	W        float64      `json:"w"`
	H        float64      `json:"h"`
	Points   [][2]float64 `json:"points"`
}

type drawDoc struct {
	Origin  string           `json:"origin"` // "topleft" (default) or "center" (device units)
	Layer   string           `json:"layer"`  // layer label; default = current layer
	Pen     drawPenSpec      `json:"pen"`
	Strokes []drawStrokeSpec `json:"strokes"`
}

var drawCmd = &cobra.Command{
	Use:   "draw <notebook>",
	Short: "Draw native pen strokes and shapes on a notebook page",
	Long: `Writes strokes onto a page exactly as the tablet would if you drew them with the pen:
the device's own author id, CRDT ids and ordering, xochitl's per-tool point builder
(pressure, width, speed, direction) and its shape geometry (circles = 100 segments).

The spec is JSON (file or "-" for stdin):
  {
    "origin": "topleft",            // or "center" (device coords, x=0 at page centre)
    "pen": {"tool": "fineliner", "color": "black", "size": 2},
    "strokes": [
      {"path": [[100,100],[200,150],[300,100]]},
      {"shape": "circle", "center": [810,600], "radius": 120},
      {"shape": "rect", "x": 200, "y": 900, "w": 400, "h": 200},
      {"shape": "line", "from": [200,1200], "to": [1400,1200]},
      {"shape": "ellipse", "center": [810,1500], "rx": 300, "ry": 120, "rotation": 15},
      {"shape": "polygon", "points": [[300,1700],[500,1950],[100,1950]]},
      {"pen": {"tool": "highlighter", "color": "yellow"}, "path": [[200,500],[900,500]]}
    ]
  }
Paper Pro pages are 1620x2160.`,
	Example: `  remarkable draw Main --new-page --spec shapes.json
  echo '{"strokes":[{"shape":"circle","center":[810,1080],"radius":200}]}' | remarkable draw Main --spec -`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		spec, err := readDrawSpec(drawSpec)
		if err != nil {
			return err
		}

		sshT, err := getSSH()
		if err != nil {
			return err
		}
		defer sshT.Close()

		doc, err := findDoc(sshT, args[0])
		if err != nil {
			return err
		}
		content, rawContent, err := readContent(sshT, doc.ID)
		if err != nil {
			return err
		}
		pageIDs := content.PageIDs()

		author, err := resolveAuthor(sshT, drawAuthor)
		if err != nil {
			return err
		}

		// load or create the target page
		var page *rm.File
		var pageID string
		var original []byte
		if drawNewPage || len(pageIDs) == 0 {
			paper := rm.PaperPro
			if len(pageIDs) > 0 {
				if f := loadPage(sshT, doc.ID, pageIDs[len(pageIDs)-1]); f != nil {
					paper = f.PaperSize()
				}
			}
			page = rm.NewPage(author, paper)
			pageID = uuid.New().String()
		} else {
			idx := len(pageIDs) - 1
			if drawPage > 0 {
				idx = drawPage - 1
			}
			if idx < 0 || idx >= len(pageIDs) {
				return fmt.Errorf("page %d does not exist (notebook has %d pages)", drawPage, len(pageIDs))
			}
			pageID = pageIDs[idx]
			rc, err := sshT.ReadFile(doc.ID, pageID+".rm")
			if err != nil {
				return err
			}
			original, _ = io.ReadAll(rc)
			rc.Close()
			if page, err = rm.Decode(original); err != nil {
				return err
			}
		}

		ids, err := applyDrawSpec(page, author, spec)
		if err != nil {
			return err
		}
		data := page.Encode()

		// self-check: what we write must decode cleanly and re-encode identically
		chk, err := rm.DecodeStrict(data)
		if err != nil || !bytes.Equal(chk.Encode(), data) {
			return fmt.Errorf("internal error: generated page does not round-trip: %v", err)
		}

		if drawDryRun != "" {
			if err := os.WriteFile(drawDryRun, data, 0o644); err != nil {
				return err
			}
			output(map[string]any{"file": drawDryRun, "strokes": len(ids), "bytes": len(data), "status": "dry-run"})
			return nil
		}

		// write atomically, like xochitl (temp + rename)
		dir := filepath.Join("/home/root/.local/share/remarkable/xochitl", doc.ID)
		final := filepath.Join(dir, pageID+".rm")
		sshT.RunCommand(fmt.Sprintf("mkdir -p %q", dir))
		if err := sshT.WriteRawFile(final+".tmp", data); err != nil {
			return err
		}
		if _, err := sshT.RunCommand(fmt.Sprintf("mv -f %q %q", final+".tmp", final)); err != nil {
			return err
		}
		if drawNewPage || len(pageIDs) == 0 {
			if err := addPageToContentAtEnd(sshT, doc.ID, rawContent, pageID); err != nil {
				return err
			}
		}
		if !drawNoRestart {
			sshT.RestartUI()
		}

		strIDs := make([]string, len(ids))
		for i, id := range ids {
			strIDs[i] = id.String()
		}
		output(map[string]any{
			"id":            doc.ID,
			"name":          doc.Name,
			"pageId":        pageID,
			"author":        author.String(),
			"strokes":       strIDs,
			"bytes":         len(data),
			"previousBytes": len(original),
			"newPage":       drawNewPage || len(pageIDs) == 0,
			"status":        "drawn",
		})
		return nil
	},
}

func readDrawSpec(path string) (*drawDoc, error) {
	var raw []byte
	var err error
	switch path {
	case "":
		return nil, fmt.Errorf("--spec is required (JSON file or - for stdin)")
	case "-":
		raw, err = io.ReadAll(os.Stdin)
	default:
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	var d drawDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("bad spec: %w", err)
	}
	if len(d.Strokes) == 0 {
		return nil, fmt.Errorf("spec has no strokes")
	}
	return &d, nil
}

func loadPage(t interface {
	ReadFile(string, string) (io.ReadCloser, error)
}, docID, pageID string) *rm.File {
	rc, err := t.ReadFile(docID, pageID+".rm")
	if err != nil {
		return nil
	}
	data, _ := io.ReadAll(rc)
	rc.Close()
	f, err := rm.Decode(data)
	if err != nil {
		return nil
	}
	return f
}

// resolveAuthor returns the tablet's own author uuid: UUIDv5(X500, serial),
// the serial read on-device from the device-id claim of xochitl's
// device token (the token itself never leaves the tablet)
func resolveAuthor(sshT interface {
	RunCommand(string) (string, error)
}, override string) (uuid.UUID, error) {
	if override != "" {
		return uuid.Parse(override)
	}
	out, err := sshT.RunCommand(`p=$(sed -n 's/^devicetoken=//p' /home/root/.config/remarkable/xochitl.conf | cut -d. -f2 | tr '_-' '/+'); ` +
		`while [ $(( ${#p} % 4 )) -ne 0 ]; do p="$p="; done; ` +
		`echo "$p" | base64 -d 2>/dev/null | grep -o '"device-id":"[^"]*"' | cut -d'"' -f4`)
	serial := strings.TrimSpace(out)
	if err != nil || serial == "" {
		return uuid.UUID{}, fmt.Errorf("cannot determine device serial (is the tablet paired with the cloud?); pass --author <uuid>")
	}
	return rm.DeviceAuthorUUID(serial), nil
}

func toPen(base drawPenSpec, over *drawPenSpec) (rm.Pen, error) {
	s := base
	if over != nil {
		if over.Tool != "" {
			s.Tool = over.Tool
		}
		if over.Color != "" {
			s.Color = over.Color
		}
		if over.Size != 0 {
			s.Size = over.Size
		}
		if over.Pressure != 0 {
			s.Pressure = over.Pressure
		}
		if over.TiltX != 0 || over.TiltY != 0 {
			s.TiltX, s.TiltY = over.TiltX, over.TiltY
		}
		s.Left = s.Left || over.Left
	}
	if s.Tool == "" {
		s.Tool = "fineliner"
	}
	tool, err := rm.ParseTool(s.Tool)
	if err != nil {
		return rm.Pen{}, err
	}
	color, argb, err := rm.ParseColor(s.Color)
	if err != nil {
		return rm.Pen{}, err
	}
	return rm.Pen{
		Tool: tool, Color: color, ARGB: argb, Size: s.Size,
		Pressure: s.Pressure, TiltX: s.TiltX, TiltY: s.TiltY, LeftHanded: s.Left,
	}, nil
}

// applyDrawSpec adds every stroke of the spec to the page
func applyDrawSpec(page *rm.File, author uuid.UUID, spec *drawDoc) ([]rm.CrdtId, error) {
	ed := page.NewEditor(author)

	layer := page.CurrentLayer()
	if spec.Layer != "" {
		found := false
		for _, l := range page.Layers() {
			if l.Label == spec.Layer {
				layer, found = l.NodeID, true
			}
		}
		if !found {
			layer = ed.AddLayer(spec.Layer)
		}
	}

	paper := page.PaperSize()
	dx := 0.0
	if spec.Origin == "" || spec.Origin == "topleft" {
		dx = -float64(paper.A) / 2
	}
	v := func(p [2]float64) rm.Vec { return rm.Vec{X: p[0] + dx, Y: p[1]} }

	var ids []rm.CrdtId
	for i, s := range spec.Strokes {
		pen, err := toPen(spec.Pen, s.Pen)
		if err != nil {
			return nil, fmt.Errorf("stroke %d: %w", i, err)
		}
		pen.Seed = int64(i + 1)

		var lv *rm.LineValue
		switch {
		case len(s.Samples) > 0:
			samples := make([]rm.Sample, len(s.Samples))
			for k, x := range s.Samples {
				samples[k] = rm.Sample{X: x.X + dx, Y: x.Y, Pressure: x.Pressure, TiltX: x.TiltX, TiltY: x.TiltY}
			}
			lv = pen.StrokeFromSamples(samples)
		case len(s.Path) > 0:
			path := make([]rm.Vec, len(s.Path))
			for k, p := range s.Path {
				path[k] = v(p)
			}
			lv = pen.Stroke(path)
		case s.Shape != "":
			geom, err := shapeGeometry(s, v)
			if err != nil {
				return nil, fmt.Errorf("stroke %d: %w", i, err)
			}
			lv = pen.Shape(geom)
		default:
			return nil, fmt.Errorf("stroke %d: needs path, samples or shape", i)
		}

		id, err := ed.AddLine(layer, lv)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func shapeGeometry(s drawStrokeSpec, v func([2]float64) rm.Vec) ([]rm.Vec, error) {
	const step = 19 // firmware polygon spacing seen in recognised shapes
	switch strings.ToLower(s.Shape) {
	case "line":
		return rm.LinePath(v(s.From), v(s.To), step), nil
	case "circle":
		if s.Radius <= 0 {
			return nil, fmt.Errorf("circle needs radius")
		}
		return rm.CirclePath(v(s.Center), s.Radius), nil
	case "ellipse":
		if s.RX <= 0 || s.RY <= 0 {
			return nil, fmt.Errorf("ellipse needs rx and ry")
		}
		n := int(math.Max(58, math.Min(110, (s.RX+s.RY)/4)))
		return rm.EllipsePath(v(s.Center), s.RX, s.RY, s.Rotation*math.Pi/180, n), nil
	case "rect", "rectangle":
		o := v([2]float64{s.X, s.Y})
		return rm.RectPath(o.X, o.Y, s.W, s.H, step), nil
	case "polygon", "triangle", "quad":
		if len(s.Points) < 3 {
			return nil, fmt.Errorf("polygon needs at least 3 points")
		}
		pts := make([]rm.Vec, len(s.Points))
		for i, p := range s.Points {
			pts[i] = v(p)
		}
		return rm.PolygonPath(pts, step), nil
	}
	return nil, fmt.Errorf("unknown shape %q", s.Shape)
}

func init() {
	drawCmd.Flags().StringVar(&drawSpec, "spec", "", "JSON drawing spec file, or - for stdin (required)")
	drawCmd.Flags().IntVar(&drawPage, "page", 0, "page number (1-indexed, 0=last)")
	drawCmd.Flags().BoolVar(&drawNewPage, "new-page", false, "draw on a new page appended to the notebook")
	drawCmd.Flags().StringVar(&drawAuthor, "author", "", "author uuid override (default: this tablet's own id)")
	drawCmd.Flags().BoolVar(&drawNoRestart, "no-restart", false, "do not restart the UI after writing")
	drawCmd.Flags().StringVar(&drawDryRun, "dry-run", "", "write the resulting .rm to this local path instead of the device")
	rootCmd.AddCommand(drawCmd)
}
