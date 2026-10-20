package rm

import (
	"math"
	"math/rand"

	"github.com/itsfabioroma/remarkable-cli/pkg/model"
)

// pen.go: synthesise strokes the way xochitl 3.29 builds them from live
// stylus input, so written lines are indistinguishable from hand-drawn ones.
//
// Pipeline (reverse engineered from xochitl):
//   digitizer sample {x, y, pressure, tiltX, tiltY}
//   -> pressure EMA (a=0.3), tilt EMA (a=0.45)
//   -> per-tool point builder: v2 (FUN_00e06be0) for tools
//      13,14,15,16,19,20,21,23, v1 (FUN_00e07330) for the rest
//   -> stored Point {x, y, speed*4, width*4, dir*255/2pi, pressure*255}
//      with round-half-away-from-zero, unsigned saturation (fcvtau)
//
// Stored strokes keep roughly every 2nd-3rd digitizer sample while speed is
// computed per raw sample (corpus: speed/spacing ~ 0.38 for fineliner).

// ColorArgb (9) means "use the ARGB field" (tag 8)
const ColorArgb model.PenColor = 9

// DefaultARGB is xochitl's default colour per PenColor (rodata 0x12b7650)
var DefaultARGB = map[model.PenColor]uint32{
	0: 0xff000000, 1: 0xff909090, 2: 0xffffffff, 3: 0xffffed75,
	4: 0xffacff85, 5: 0xfff29eff, 6: 0xff304ae0, 7: 0xffc23132,
	8: 0x40000000, 10: 0xff91da71, 11: 0xff74d2e8, 12: 0xffc07fd2,
	13: 0xfffae719, 14: 0xffbeeafe, 15: 0xffffc38c, 16: 0xffc7c7c6,
}

// highlighterPalette maps plain colours to their highlighter variants
var highlighterPalette = map[model.PenColor]model.PenColor{
	13: 3, 10: 4, 12: 5, 6: 14, 7: 15, 1: 16, 11: 14,
}

// Vec is a 2D point in page units (x=0 at page centre, y=0 at top, y down)
type Vec struct{ X, Y float64 }

// Sample is one (filtered) digitizer sample in page units
type Sample struct {
	X, Y         float64
	Pressure     float64 // 0..1
	TiltX, TiltY float64 // radians, 0 = upright
}

// Pen describes the tool as selected in the device toolbar
type Pen struct {
	Tool  model.PenType
	Color model.PenColor
	ARGB  uint32  // used when Color == ColorArgb (highlighter, shader, custom)
	Size  float64 // 1 thin, 2 medium, 3 thick
	Zoom  float64 // view zoom while drawing (1 = 100%)

	Pressure     float64 // typical hand pressure 0..1 (0 = tool default)
	TiltX, TiltY float64 // pen tilt in radians (0,0 = tool default)
	LeftHanded   bool
	Seed         int64 // jitter seed; strokes are deterministic per seed
}

// Thickness is the stored thickness_scale (size divided by zoom)
func (p Pen) Thickness() float64 {
	zoom := p.Zoom
	if zoom == 0 {
		zoom = 1
	}
	size := p.Size
	if size == 0 {
		size = 2
	}
	return size / zoom
}

func (p Pen) defaults() Pen {
	if p.Size == 0 {
		p.Size = 2
	}
	if p.Zoom == 0 {
		p.Zoom = 1
	}
	if p.Pressure == 0 {
		switch p.Tool {
		case model.PenBallpoint2, model.PenBallpoint, model.PenPencil2:
			p.Pressure = 0.55
		default:
			p.Pressure = 0.4
		}
	}
	if p.TiltX == 0 && p.TiltY == 0 {
		p.TiltX, p.TiltY = 0.35, -0.3
	}
	// the toolbar stores highlighter/shader colours as ARGB
	if (p.Tool == model.PenHighlighter2 || p.Tool == model.PenShader) && p.Color != ColorArgb {
		c := p.Color
		if p.Tool == model.PenHighlighter2 {
			// plain colours map onto the highlighter palette
			if hc, ok := highlighterPalette[c]; ok {
				c = hc
			}
		}
		argb, ok := DefaultARGB[c]
		if !ok || c == model.ColorBlack {
			argb = DefaultARGB[3]
		}
		if p.Tool == model.PenShader {
			argb = argb&0x00ffffff | 0x8c000000
		}
		p.Color, p.ARGB = ColorArgb, argb
	}
	return p
}

// usesV2Builder reports which xochitl point builder a tool goes through
func usesV2Builder(t model.PenType) bool {
	d := int(t) - 13
	return d >= 0 && d < 11 && (0x5cf>>d)&1 == 1
}

// --- point builder (port of FUN_00e06be0 / FUN_00e07330) ---

type builder struct {
	pen   Pen
	thick float64
	scale float64
	k     float64 // digitizer rate factor (rate/200)

	q, r      *Sample // previous two samples
	prevPt    *pointF
	points    []pointF
	smoothedP float64
	smoothedT [2]float64
	haveP     bool
}

// pointF is a stored point before integer encoding
type pointF struct {
	x, y                    float64
	speed, width, dir, pres float64 // pres in 0..1
}

func newBuilder(p Pen) *builder {
	return &builder{pen: p, thick: p.Thickness(), scale: p.Zoom, k: 1}
}

// filter applies xochitl's pressure/tilt EMA (FUN_009295f0)
func (b *builder) filter(s Sample) Sample {
	if !b.haveP {
		b.smoothedP, b.smoothedT = s.Pressure, [2]float64{s.TiltX, s.TiltY}
		b.haveP = true
	} else {
		a := 0.3
		if b.pen.Tool == model.PenPaintbrush2 {
			a = 0.1
		}
		b.smoothedP = (1-a)*b.smoothedP + a*s.Pressure
		b.smoothedT[0] = 0.55*b.smoothedT[0] + 0.45*s.TiltX
		b.smoothedT[1] = 0.55*b.smoothedT[1] + 0.45*s.TiltY
	}
	s.Pressure, s.TiltX, s.TiltY = b.smoothedP, b.smoothedT[0], b.smoothedT[1]
	return s
}

func wrap2pi(a float64) float64 {
	a = math.Mod(a, 2*math.Pi)
	if a < 0 {
		a += 2 * math.Pi
	}
	return a
}

func wrapPi(a float64) float64 {
	a = wrap2pi(a)
	if a > math.Pi {
		a -= 2 * math.Pi
	}
	return a
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func tiltAngle(tx, ty float64) float64 {
	return math.Atan(math.Sqrt(math.Tan(tx)*math.Tan(tx) + math.Tan(ty)*math.Tan(ty)))
}

// thinTh is the ballpoint/mechanical thickness tweak
func thinTh(thick float64) float64 {
	if thick > 1 {
		return thick / 1.35
	}
	return thick
}

// add runs one raw sample through the builder and returns the point
func (b *builder) add(s Sample) pointF {
	P := b.filter(s)
	Q, R := &P, &P
	if b.q != nil {
		Q = b.q
	}
	if b.r != nil {
		R = b.r
	} else if b.q != nil {
		R = b.q
	}

	var pt pointF
	if usesV2Builder(b.pen.Tool) {
		pt = b.v2(P, *Q)
	} else {
		pt = b.v1(P, *Q, *R)
	}
	pt.x, pt.y = P.X, P.Y

	b.points = append(b.points, pt)
	// xochitl: on the 3rd point, a zero-width head copies point 2's attributes
	if len(b.points) == 3 && b.points[0].width == 0 {
		for i := 0; i < 2; i++ {
			x, y := b.points[i].x, b.points[i].y
			b.points[i] = b.points[2]
			b.points[i].x, b.points[i].y = x, y
		}
	}

	b.prevPt = &b.points[len(b.points)-1]
	pc := P
	b.r, b.q = b.q, &pc
	return pt
}

func (b *builder) v2(P, Q Sample) pointF {
	thick := b.thick
	seg := math.Hypot(P.X-Q.X, P.Y-Q.Y)
	speed := seg * b.scale * b.k
	dir := 0.0
	if seg > 0 {
		dir = wrap2pi(math.Atan2(P.Y-Q.Y, P.X-Q.X))
	}
	p := P.Pressure
	tilt := math.Min(1, tiltAngle(P.TiltX, P.TiltY))

	var width, pres float64
	switch b.pen.Tool {
	case model.PenMechPencil2:
		width = 4 * thinTh(thick)
		switch {
		case p < 0:
			pres = 0xb3 / 255.0
		case p > 1:
			pres = 1
		default:
			pres = (p*p*(3-2*p))*0.3 + 0.7
		}
	case model.PenPencil2:
		t := 0.0
		deg := tilt * 180 / math.Pi
		switch {
		case deg > 55:
			t = 1
		case deg >= 30:
			t = (tilt - 0.5236) / 0.4363
		}
		f := t * t
		if b.prevPt != nil {
			p = 0.8*b.prevPt.pres + 0.2*p
		}
		width = (p + 2 + 15*f) * thick
		pres = p
	case model.PenBallpoint2:
		width = math.Max(2, 3*p) * thinTh(thick)
		pres = p
	case model.PenMarker2:
		width = ((0.5*p+0.5)*tilt*tilt*10 + 2.5) * thick
		pres = p
	case 19, 20:
		width = 2 * thick
		pres = p
	case model.PenCalligraphy:
		base := 170.0
		if b.pen.LeftHanded {
			base = 40
		}
		tiltDir := wrap2pi(math.Atan2(math.Sin(P.TiltY), math.Sin(P.TiltX)))
		a := wrapPi(dir - tiltDir - (math.Pi/2 - base*math.Pi/180))
		f := math.Max(0, (math.Pi/3-math.Abs(a))/(math.Pi/3))
		width = math.Max(1.5, (f*p*4.5+1)*thick)
		if b.prevPt != nil {
			width = 0.25*width + 0.75*b.prevPt.width
		}
		pres = p
	case model.PenShader:
		var sc float64
		switch {
		case p < 0.1:
			sc = 1.0 / 3
		case p > 0.3:
			sc = 1
		default:
			t := (p - 0.1) / 0.2
			sc = t + (1-t)/3
		}
		width = (10*thick + 2) * sc
		if b.prevPt != nil {
			speed = 0.1*speed + 0.9*b.prevPt.speed
		}
		pres = p
	default:
		width = 2 * thick
		pres = p
	}
	return pointF{speed: speed, width: width, dir: dir, pres: pres}
}

func (b *builder) v1(P, Q, R Sample) pointF {
	thick := b.thick
	tool := b.pen.Tool
	pAvg := math.Min(1, (P.Pressure+Q.Pressure)/2)

	segPQ := math.Hypot(P.X-Q.X, P.Y-Q.Y)
	segQR := math.Hypot(Q.X-R.X, Q.Y-R.Y)
	a1, a2 := 0.0, 0.0
	if segPQ > 0 {
		a1 = wrap2pi(math.Atan2(P.Y-Q.Y, P.X-Q.X))
	}
	if segQR > 0 {
		a2 = wrap2pi(math.Atan2(Q.Y-R.Y, Q.X-R.X))
	} else {
		a2 = a1
	}
	dir := (a1 + a2) / 2 // naive average, as the firmware does
	speed := (segPQ + segQR) / 2 * b.scale * b.k

	// speed thinning (tools 0, 1, 3, 12)
	switch tool {
	case model.PenPaintbrush, model.PenPencil, model.PenMarker, model.PenPaintbrush2:
		pAvg *= clamp(1-(speed/b.scale)/100, 0.5, 1)
	}

	var width float64
	pres := pAvg
	switch tool {
	case model.PenPaintbrush, model.PenPaintbrush2:
		pp := math.Max(0.25, pAvg)
		w := 5*math.Pow(P.TiltX*P.TiltX+P.TiltY*P.TiltY, 2) + 10*math.Pow(pp, 4.5)
		if w < 2 {
			width = 2 * thick
		} else {
			width = thick * w
		}
		pres = pp
	case model.PenBallpoint:
		if math.Abs(thick-1) < 1e-6 {
			pAvg = math.Max(pAvg, 0.7)
		}
		width = thinTh(thick) * math.Trunc(math.Max(2, 3*pAvg))
	case model.PenPencil:
		width = thick / 1.5 * math.Trunc(clamp(1.5+1.5*pAvg, 1.5, 40))
	case model.PenMarker:
		width = thick * math.Trunc(clamp(math.Min(4, 4*pAvg*pAvg)+2.5, 2, 20))
	case model.PenHighlighter, model.PenHighlighter2:
		width = 30 * thick
	case model.PenEraser, 22:
		width = 10 * thick
	case model.PenMechPencil:
		width = 3 * thinTh(thick)
	case model.PenEraserArea, 10, 11:
		width = 4
	default: // fineliner 4/17
		width = 2 * thick
	}
	// note: no global 2px floor - device fineliner at thick 0.568 stores
	// width 1.25 (u16 5); per-tool floors are applied to the unscaled base
	return pointF{speed: speed, width: width, dir: dir, pres: pres}
}

// --- encoding ---

// fcvtau: round half away from zero, saturate to [0, max]
func roundSat(v, max float64) float64 {
	if v <= 0 || math.IsNaN(v) {
		return 0
	}
	return math.Min(math.Round(v), max)
}

func (pt pointF) encode() Point {
	return Point{
		X:         float32(pt.x),
		Y:         float32(pt.y),
		Speed:     uint16(roundSat(pt.speed*4, math.MaxUint16)),
		Width:     uint16(roundSat(pt.width*4, math.MaxUint16)),
		Direction: uint8(roundSat(pt.dir*255/(2*math.Pi), 255)),
		Pressure:  uint8(roundSat(pt.pres*255, 255)),
	}
}

func (p Pen) lineValue(pts []Point) *LineValue {
	v := &LineValue{
		Tool:           uint32(p.Tool),
		Color:          uint32(p.Color),
		ThicknessScale: p.Thickness(),
		Points:         pts,
		Timestamp:      CrdtId{0, 1}, // what the device writes for live strokes
	}
	if p.Color == ColorArgb {
		argb := p.ARGB
		if argb == 0 {
			argb = 0xff000000
		}
		v.ARGB = &argb
	}
	return v
}

// --- public drawing API ---

// StrokeFromSamples builds a line from exact digitizer samples, storing
// every sample (no motion simulation, no decimation)
func (p Pen) StrokeFromSamples(samples []Sample) *LineValue {
	p = p.defaults()
	b := newBuilder(p)
	for _, s := range samples {
		b.add(s)
	}
	pts := make([]Point, len(b.points))
	for i, pt := range b.points {
		pts[i] = pt.encode()
	}
	return p.lineValue(pts)
}

// Stroke draws a freehand stroke along path as a hand would: the pen
// accelerates and decelerates along the polyline, the digitizer samples
// it, pressure ramps in and out, and roughly every 2nd-3rd sample is kept.
func (p Pen) Stroke(path []Vec) *LineValue {
	p = p.defaults()
	rng := rand.New(rand.NewSource(p.Seed ^ int64(len(path))*7919))
	raw := p.simulate(path, rng)

	b := newBuilder(p)
	for _, s := range raw {
		b.add(s)
	}
	built := b.points

	// keep a subset of samples, like the device does
	var pts []Point
	next := 0
	for i, pt := range built {
		if i == next || i == len(built)-1 {
			pts = append(pts, pt.encode())
			next = i + 2 + rng.Intn(2)
		}
	}
	return p.lineValue(pts)
}

// simulate turns a polyline into digitizer samples with a natural
// velocity and pressure profile
func (p Pen) simulate(path []Vec, rng *rand.Rand) []Sample {
	if len(path) == 0 {
		return nil
	}
	if len(path) == 1 {
		path = []Vec{path[0], {path[0].X + 0.5, path[0].Y + 0.5}}
	}

	// cumulative arc length
	cum := make([]float64, len(path))
	for i := 1; i < len(path); i++ {
		cum[i] = cum[i-1] + math.Hypot(path[i].X-path[i-1].X, path[i].Y-path[i-1].Y)
	}
	total := cum[len(cum)-1]

	// minimum-jerk motion: s(tau) = L(10tau^3 - 15tau^4 + 6tau^5), sampled at
	// the digitizer rate with ~1 unit mean travel per sample (stored
	// spacing ~2.6 after decimation, as on device)
	mean := 0.8 + 0.6*rng.Float64()
	n := int(math.Max(3, math.Ceil(total/mean)))
	var out []Sample
	seg := 0
	for i := 0; i <= n; i++ {
		tau := float64(i) / float64(n)
		s := total * (10*math.Pow(tau, 3) - 15*math.Pow(tau, 4) + 6*math.Pow(tau, 5))

		for seg < len(path)-2 && cum[seg+1] < s {
			seg++
		}
		l := cum[seg+1] - cum[seg]
		f := 0.0
		if l > 0 {
			f = clamp((s-cum[seg])/l, 0, 1)
		}
		x := path[seg].X + f*(path[seg+1].X-path[seg].X)
		y := path[seg].Y + f*(path[seg+1].Y-path[seg].Y)

		// pressure: touch-down ramp, plateau with tremor, lift-off
		in := math.Min(1, s/6)
		outR := math.Min(1, (total-s)/4)
		pr := p.Pressure * (0.08 + 0.92*math.Sqrt(in)) * (0.35 + 0.65*math.Max(0, outR))
		pr *= 1 + 0.06*math.Sin(s/9+rng.Float64())
		out = append(out, Sample{
			X: x, Y: y,
			Pressure: clamp(pr, 0, 1),
			TiltX:    p.TiltX + 0.02*rng.NormFloat64(),
			TiltY:    p.TiltY + 0.02*rng.NormFloat64(),
		})
	}
	return out
}

// Shape draws a recognised shape the way xochitl stores one after
// draw-and-hold: the clean geometry, with speed/width/direction/pressure
// carried over from a hand-drawn stroke along the same outline.
func (p Pen) Shape(geom []Vec) *LineValue {
	p = p.defaults()
	hand := p.Stroke(jitter(geom, rand.New(rand.NewSource(p.Seed+1))))
	if len(hand.Points) == 0 || len(geom) == 0 {
		return hand
	}

	pts := make([]Point, len(geom))
	n := len(hand.Points)
	for i, g := range geom {
		src := hand.Points[i*(n-1)/max(1, len(geom)-1)]
		src.X, src.Y = float32(g.X), float32(g.Y)
		pts[i] = src
	}
	hand.Points = pts
	return hand
}

// jitter adds a small hand tremor to an ideal outline
func jitter(geom []Vec, rng *rand.Rand) []Vec {
	out := make([]Vec, len(geom))
	for i, g := range geom {
		out[i] = Vec{g.X + 0.6*rng.NormFloat64(), g.Y + 0.6*rng.NormFloat64()}
	}
	return out
}

// --- shape geometry, as produced by the firmware's shape detector ---

// CirclePath: 100 uniform segments, closed (101 points, last == first)
func CirclePath(c Vec, r float64) []Vec {
	return EllipsePath(c, r, r, 0, 100)
}

// EllipsePath: n uniform angular segments, closed, rotated by rot radians
func EllipsePath(c Vec, rx, ry, rot float64, n int) []Vec {
	if n <= 0 {
		n = 64
	}
	out := make([]Vec, 0, n+1)
	cr, sr := math.Cos(rot), math.Sin(rot)
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		x, y := rx*math.Cos(a), ry*math.Sin(a)
		out = append(out, Vec{c.X + x*cr - y*sr, c.Y + x*sr + y*cr})
	}
	return append(out, out[0])
}

// PolygonPath: closed outline with points at a fixed arc-length step
func PolygonPath(corners []Vec, step float64) []Vec {
	if len(corners) == 0 {
		return nil
	}
	closed := append(append([]Vec{}, corners...), corners[0])
	return resample(closed, step)
}

// RectPath is an axis-aligned rectangle (top-left, size)
func RectPath(x, y, w, h, step float64) []Vec {
	return PolygonPath([]Vec{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}, step)
}

// LinePath is a straight line sampled at step
func LinePath(a, b Vec, step float64) []Vec {
	return resample([]Vec{a, b}, step)
}

// resample walks a polyline emitting points every step units, keeping corners
func resample(path []Vec, step float64) []Vec {
	if step <= 0 {
		step = 19
	}
	out := []Vec{path[0]}
	for i := 1; i < len(path); i++ {
		a, b := path[i-1], path[i]
		l := math.Hypot(b.X-a.X, b.Y-a.Y)
		n := int(math.Max(1, math.Round(l/step)))
		for k := 1; k <= n; k++ {
			f := float64(k) / float64(n)
			out = append(out, Vec{a.X + f*(b.X-a.X), a.Y + f*(b.Y-a.Y)})
		}
	}
	return out
}
