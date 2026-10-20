package rm

import (
	"math"
	"os"
	"sort"
	"testing"

	"github.com/itsfabioroma/remarkable-cli/pkg/model"
)

// For tools whose stored pressure byte is the builder's p, the builder
// must reproduce the stored width of every real device point.
func TestBuilderWidthMatchesDevice(t *testing.T) {
	checked := map[uint32]int{}
	for _, path := range corpusFiles(t) {
		data, _ := os.ReadFile(path)
		f, _ := Decode(data)
		for _, b := range f.Blocks {
			it, ok := b.(*SceneItemBlock)
			if !ok {
				continue
			}
			lv, ok := it.Value.(*LineValue)
			if !ok {
				continue
			}
			tool := model.PenType(lv.Tool)
			switch tool {
			case model.PenFineliner2, model.PenBallpoint2, model.PenHighlighter2, model.PenMechPencil2, model.PenShader:
			default:
				continue
			}
			bl := newBuilder(Pen{Tool: tool, Size: lv.ThicknessScale, Zoom: 1})
			for i, p := range lv.Points {
				if i < 2 {
					continue // head points may copy point 2's attributes
				}
				pr := float64(p.Pressure) / 255
				var pt pointF
				if usesV2Builder(tool) {
					pt = bl.v2(Sample{Pressure: pr}, Sample{Pressure: pr})
				} else {
					pt = bl.v1(Sample{Pressure: pr}, Sample{Pressure: pr}, Sample{Pressure: pr})
				}
				got := pt.encode().Width
				if d := int(got) - int(p.Width); d < -1 || d > 1 {
					t.Fatalf("%s tool %d thick %v p=%d: width %d, device %d", path, tool, lv.ThicknessScale, p.Pressure, got, p.Width)
				}
				checked[lv.Tool]++
			}
		}
	}
	t.Logf("points checked per tool: %v", checked)
}

func median(v []float64) float64 {
	sort.Float64s(v)
	if len(v) == 0 {
		return 0
	}
	return v[len(v)/2]
}

// Synthesised strokes must look statistically like device strokes
func TestStrokeLooksNative(t *testing.T) {
	pen := Pen{Tool: model.PenFineliner2, Size: 2, Seed: 1}
	var path []Vec
	for i := 0; i <= 200; i++ {
		x := float64(i)
		path = append(path, Vec{x, 30 * math.Sin(x/20)})
	}
	lv := pen.Stroke(path)

	var segs, ratios, pres []float64
	for i := 1; i < len(lv.Points); i++ {
		a, b := lv.Points[i-1], lv.Points[i]
		seg := math.Hypot(float64(b.X-a.X), float64(b.Y-a.Y))
		segs = append(segs, seg)
		if seg > 0.3 {
			ratios = append(ratios, float64(b.Speed)/4/seg)
		}
		pres = append(pres, float64(b.Pressure)/255)
		if b.Width != 16 {
			t.Fatalf("fineliner medium width must be 16, got %d", b.Width)
		}
	}
	// device fineliner: spacing p50 ~2.6-3.0, speed/spacing p50 ~0.38, pressure p50 ~0.34
	if m := median(segs); m < 1.5 || m > 4.5 {
		t.Errorf("spacing median %.2f", m)
	}
	if m := median(ratios); m < 0.25 || m > 0.6 {
		t.Errorf("speed/spacing median %.2f", m)
	}
	if m := median(pres); m < 0.2 || m > 0.6 {
		t.Errorf("pressure median %.2f", m)
	}
	if lv.Points[0].Speed != 0 || lv.Points[0].Direction != 0 {
		t.Errorf("first point must have zero speed and direction")
	}
}

func TestCircleShapeGeometry(t *testing.T) {
	g := CirclePath(Vec{0, 500}, 100)
	if len(g) != 101 || g[0] != g[100] {
		t.Fatalf("circle must be 101 closed points, got %d", len(g))
	}
	lv := Pen{Tool: model.PenBallpoint2, Size: 2}.Shape(g)
	if len(lv.Points) != 101 {
		t.Fatalf("shape points %d", len(lv.Points))
	}
}
