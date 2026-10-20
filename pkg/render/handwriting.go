package render

import (
	"math"
	"math/rand"
	"strings"

	"github.com/itsfabioroma/remarkable-cli/pkg/encoding/rm"
	"github.com/itsfabioroma/remarkable-cli/pkg/model"
)

// HandOptions controls handwritten text layout (device units: x=0 at page
// centre, y down from the top)
type HandOptions struct {
	Left, Top  float64 // first line's top-left corner
	Width      float64 // wrap width
	CapHeight  float64 // height of capitals in page units (0 = 46)
	Slant      float64 // forward slant in degrees (0 = 7)
	Seed       int64
	LineHeight float64 // 0 = 2.1 x cap height
}

// Handwrite lays text out like a person writing it: rounded glyphs, a
// forward slant, a wandering baseline and uneven letter size and spacing.
// It returns one polyline per pen stroke, in writing order, to be fed to
// rm.Pen.Stroke. It also returns the y of the last baseline.
func Handwrite(text string, o HandOptions) ([][]rm.Vec, float64) {
	if o.CapHeight == 0 {
		o.CapHeight = 46
	}
	if o.Slant == 0 {
		o.Slant = 7
	}
	if o.LineHeight == 0 {
		o.LineHeight = 2.1 * o.CapHeight
	}
	rng := rand.New(rand.NewSource(o.Seed))
	scale := o.CapHeight / 20 // font capitals are 20 units tall
	shear := math.Tan(o.Slant * math.Pi / 180)

	var out [][]rm.Vec
	y := o.Top
	for _, para := range strings.Split(text, "\n") {
		x := o.Left
		drift := 0.0 // baseline random walk
		words := strings.Fields(para)
		for wi, word := range words {
			if x > o.Left && x+wordWidth(word)*scale > o.Left+o.Width {
				x = o.Left
				y += o.LineHeight * (0.97 + 0.06*rng.Float64())
				drift = 0
			}
			// a word tends to tilt a little as a whole
			wordTilt := (rng.Float64() - 0.5) * 0.03

			for _, r := range word {
				cd, ok := model.StrokeFont[r]
				if !ok {
					x += 8 * scale
					continue
				}
				gs := scale * (0.93 + 0.12*rng.Float64()) // per-letter size
				rot := (rng.Float64() - 0.5) * 0.05       // per-letter wobble
				drift = clampF(drift+rng.NormFloat64()*0.6, -4, 4)
				ox, oy := x, y+drift

				for _, st := range cd.Strokes {
					pts := make([]rm.Vec, len(st.Points))
					for i, p := range st.Points {
						px := float64(p.X) - float64(cd.Width)/2
						py := float64(p.Y) - 20 // relative to baseline
						// rotate about the glyph's baseline centre
						cr, sr := math.Cos(rot+wordTilt), math.Sin(rot+wordTilt)
						px, py = px*cr-py*sr, px*sr+py*cr
						pts[i] = rm.Vec{
							X: ox + (px+float64(cd.Width)/2)*gs - py*gs*shear,
							Y: oy + (20+py)*gs,
						}
					}
					out = append(out, roundStroke(pts))
				}
				x += (float64(cd.Width) + 2.2 + rng.Float64()*1.6) * gs
			}
			if wi < len(words)-1 {
				x += (7 + 3*rng.Float64()) * scale
			}
		}
		y += o.LineHeight * (0.97 + 0.06*rng.Float64())
	}
	return out, y
}

func wordWidth(w string) float64 {
	n := 0.0
	for _, r := range w {
		if cd, ok := model.StrokeFont[r]; ok {
			n += float64(cd.Width) + 3
		} else {
			n += 8
		}
	}
	return n
}

// roundStroke softens the font's sharp corners (Chaikin, 2 passes) so the
// strokes look written rather than plotted; endpoints are kept
func roundStroke(p []rm.Vec) []rm.Vec {
	if len(p) < 3 {
		return p
	}
	for pass := 0; pass < 2; pass++ {
		q := []rm.Vec{p[0]}
		for i := 0; i < len(p)-1; i++ {
			a, b := p[i], p[i+1]
			q = append(q,
				rm.Vec{X: 0.75*a.X + 0.25*b.X, Y: 0.75*a.Y + 0.25*b.Y},
				rm.Vec{X: 0.25*a.X + 0.75*b.X, Y: 0.25*a.Y + 0.75*b.Y})
		}
		p = append(q, p[len(p)-1])
	}
	return p
}

func clampF(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
