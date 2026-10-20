# xochitl 3.29.0.153 — pen input → stored stroke (CrdtLineItem) RE findings

Target: `/usr/bin/xochitl` sha256 `9d6d844d…42dd4` (aarch64, stripped). Ghidra addr = objdump vaddr + 0x100000.
Corpus: 106 `.rm` files from the device (`scratchpad/dev/all`), Main notebook (`scratchpad/dev/main`).
Tags: **[O]** observed in binary, **[C]** corroborated by corpus, **[I]** inferred.
Scripts: `scratchpad/tools/{lines,penstats,ptfit,dirfit,validate,speedfit,kfit,dirrules}.py`; decompiles in `scratchpad/dev/decomp_pen/`.

---

## 1. Enums

### Tool (CrdtLineItem value tag1, u32)
magic_enum `string_view` name table at 0x18b7538 (values contiguous 0..23) **[O]**, values corroborated by corpus (12–18, 21, 23 seen) **[C]**.

| v | name | builder path | | v | name | builder path |
|---|------|------|-|---|------|------|
| 0 | Paintbrush | v1 | | 12 | Paintbrushv2 | v1 |
| 1 | Pencil | v1 | | 13 | SharpPencilv2 (Mechanical pencil) | v2 |
| 2 | Ballpoint | v1 | | 14 | Pencilv2 | v2 |
| 3 | Marker | v1 | | 15 | Ballpointv2 | v2 |
| 4 | Fineliner | v1 | | 16 | Markerv2 | v2 |
| 5 | Highlighter | v1 | | 17 | Finelinerv2 | v1 |
| 6 | Eraser | v1 | | 18 | Highlighterv2 | v1 |
| 7 | SharpPencil | v1 | | 19 | SolidPen | v2 |
| 8 | EraseSection | v1 | | 20 | ReservedPen | v2 |
| 9 | ClearPage | – | | 21 | Calligraphy | v2 |
| 10 | ZoomTool | – | | 22 | MaskedEraser | v1 |
| 11 | SelectionTool | – | | 23 | ShadingMarker (Shader) | v2 |

v2 path = `FUN_00e06be0`, chosen when `(tool-13) < 11 && (0x5cf >> (tool-13)) & 1` (tools 13,14,15,16,19,20,21,23) **[O]**; everything else → `FUN_00e07330` (v1). Current device UI writes the v2 ids (12–18, 21, 23) **[C]**.

### Color (tag2, u32) and ARGB (tag8, u32)
Name table at 0x18b76c8 **[O]**; default ARGB per color at file offset 0x12b7650 (u32 LE, 0xAARRGGBB) **[O]**:

| v | name | ARGB | | v | name | ARGB |
|---|------|------|-|---|------|------|
| 0 | Black | ff000000 | | 9 | **ArgbCode** | (use tag8) |
| 1 | Gray | ff909090 | | 10 | Green | ff91da71 |
| 2 | White | ffffffff | | 11 | Cyan | ff74d2e8 |
| 3 | HighlighterYellow | ffffed75 | | 12 | Magenta | ffc07fd2 |
| 4 | HighlighterGreen | ffacff85 | | 13 | Yellow | fffae719 |
| 5 | HighlighterPink | fff29eff | | 14 | HighlighterBlue | ffbeeafe |
| 6 | Blue | ff304ae0 | | 15 | HighlighterOrange | ffffc38c |
| 7 | Red | ffc23132 | | 16 | HighlighterGray | ffc7c7c6 |
| 8 | HighlighterStackedGray | 40000000 | | 17 | LastColor (sentinel) | |

Tag8 present **iff color == 9 (ArgbCode)** in all 14 643 corpus lines **[C]**. Highlighterv2 yellow is stored as `color=9, argb=0xffffed75` (= HighlighterYellow value) **[C]**; shader seen with `color=9, argb=0x8cfadd19` (alpha 0x8c) **[C]**. Line factory default: color field 9 with ARGB 0xff000000, thickness 1.0 (`FUN_00cfe650`) **[O]**. Writer rule to use: write tag8 only when color==9 **[C/I]**.

### Thickness (tag3, f64)
PenThickness enum 1=thin, 2=medium, 3=thick (icon names `qrc:/ark/icons/stroke_{thin,medium,thick}`, `FUN_0075c700`) **[O]**. Stored `thickness_scale` = size(1|2|3) ÷ view-zoom at time of drawing **[I/C]**: corpus values 1.0/2.0/3.0 dominate; odd values are consistent per notebook with one zoom factor (e.g. 2/1.862=1.0742, 3/1.862=1.6112; 2/0.479=4.1762, 1/0.479=2.0881). **Use 1.0 / 2.0 / 3.0 for a pen at 100% zoom.**
`starting_length` (tag4, f32): 0.0 in 99.5% of lines **[C]** → write 0.

---

## 2. Point format & semantics

On-disk v2 point (14 B): `f32 x, f32 y, u16 speed, u16 width, u8 direction, u8 pressure` **[O]** (`FUN_00d49220` debug print, `FUN_00c527e0` JSON→point, `FUN_00d07d80` QDataStream).

Decode **[O]**: `speed = u16/4`, `width = u16/4` (px, full stroke width), `dir = u8·2π/255` rad, `pressure = u8/255`.
Encode **[O]**: `u16(speed·4)`, `u16(width·4)`, `u8(dir·255/2π)`, `u8(p·255)`, all with **`fcvtau` = round-half-away-from-zero, unsigned-saturating** (negatives → 0). (Ghidra shows `(int)` casts — asm proves rounding; e.g. ballpoint 2·(2/1.35)·4 = 11.85 → 12, matching corpus min 12.)
Sanity limits in loader: |x|,|y| ≤ 65000, width < 1000 **[O]**.

Coordinates **[O/C]**: page units, x=0 at horizontal page center, y=0 at page top, y grows down (corpus x∈[-905,1682], y∈[-1380,8050] — pages scroll/extend). Screen sample is mapped through the view `QTransform` (screen→page) before the builder (`FUN_00925260`) **[O]**. SceneInfo paper sizes seen: 1620×2160 (Paper Pro), 1404×1872 (rM2-compatible), 820×1458 **[C]**.

---

## 3. Live pipeline (observed)

1. **Digitizer thread** `FUN_0092ef00` (DigitizerRM1xx, evdev, `XOCHITL_DIGITIZER_PATH`) **[O]**:
   - ABS_X/ABS_Y → `val/absmax · screenW|H` (screen px).
   - ABS_TILT_X: `tx = val/maxTiltX · π/2`; ABS_TILT_Y: `ty = −val/maxTiltY · π/2`.
   - ABS_PRESSURE: `p = clamp(val/2700, 0, 1)`; tilt-corrected: `θ = atan(√(tan²tx+tan²ty))`, `p = clamp(p / (cos θ · (1 − 0.05·tan θ)), 0, 1)`.
   - ABS_DISTANCE stored; pen "near" when distance < 13.
   - Sample = `{x, y, p, tx, ty}` (5×f32). Digitizer rate field default 200.0; global speed factor `K = rate/200` (setter `FUN_00e06a30`, default 1.0) **[O]**.
2. **Filter** `FUN_009295f0` **[O]**: pressure EMA `p ← 0.7·p_prev + 0.3·p` (α=0.3; 0.1 path exists for tool 12), tilt EMA α=0.45 each axis; position through a predictive/Kalman-style filter `FUN_0092dd70` (measurement noise from env `FILTER_PEN_MEASUREMENT_NOISE`, eraser `FILTER_ERASER_MEASUREMENT_NOISE` default 10000).
3. **Map** screen→page (`QTransform::map`) then **builder** `FUN_00e07330(state, sample, false, handedness)` with `s0 = scale` = renderer zoom (`FUN_00e0a040` returns `renderer[+0xa0]`), `s1 = angle offset (deg)` from `[obj+0x70]` **[O]**.
4. Builder appends exactly one Point per call (`FUN_00e04770`); when the 3rd point arrives and point0.width==0, points 0–1 copy speed/width/dir/pressure of point2 (`FUN_00e045c0`) **[O]**.

Normal save path does **no** simplification; Douglas-Peucker-like `FUN_00e04e90(…,0.1,1,0.5,1,…)` is only used by the legacy v5 fallback writer and the shape detector **[O]**.

### Builder formulas — common
Let `P`=current sample, `Q`=previous sample, `R`=one before (both initialised to `P` on first call). `thick` = line thickness_scale (f64→f32). `scale` = view zoom, `K` = rate factor (1.0).

**v2 (`FUN_00e06be0`)** **[O]**
- `seg = |P−Q|`, `speed = seg·scale·K`
- `dir = atan2(P.y−Q.y, P.x−Q.x)` wrapped to [0,2π)
- `p = P.pressure`; `tiltθ = min(1, atan(√(tan²tx+tan²ty)))`
- width / stored pressure per tool:
  - **13 SharpPencilv2**: `th = thick>1 ? thick/1.35 : thick`; `width = 4·th`; pressure byte = p<0 → 0xb3, p>1 → 0xff, else `(smoothstep(p)·0.3 + 0.7)·255` where smoothstep = p²(3−2p).
  - **14 Pencilv2**: `t = θ<30° ? 0 : θ>55° ? 1 : (θ−0.5236)/0.4363`; `f = t^(flag?4:2)`; if a previous point exists `p = 0.8·prevPressureByte/255 + 0.2·p`; `width = (p + 2 + 15·f)·thick`; pressure byte = p·255.
  - **15 Ballpointv2**: `th = thick>1 ? thick/1.35 : thick`; `width = max(2, 3p)·th`; pressure = p·255. **[C]** exact min/max (12/18 @thick 2, 18/27 @thick 3).
  - **16 Markerv2**: `width = ((0.5p+0.5)·tiltθ²·10 + 2.5)·thick`; pressure = p·255. **[C]** corpus w/thick ≥ 2.5.
  - **19/20 SolidPen/Reserved**: `width = 2·thick`.
  - **21 Calligraphy**: `base = handedness ? 40 : 170` (deg); `tiltDir = atan2(sin ty, sin tx)` in [0,2π); `a = wrap(dir − tiltDir − (π/2 − (base+angleOffset)·π/180))` into (−π,π]; `f = max(0, (π/3 − |a|)/(π/3))`; `w = max(1.5, (f·p·4.5 + 1)·thick)`; if previous point: `w = 0.25·w + 0.75·prevWidth`; pressure = p·255. **[C]** w/thick median 1.17, min 1.0 @thick 3? (1.5/3=0.5 floor rarely hit).
  - **23 Shader**: `s = p<0.1 ? 1/3 : p>0.3 ? 1 : t+(1−t)/3, t=(p−0.1)/0.2`; `width = (10·thick + 2)·s` (`FUN_00e03ab0(1,line)` = thick·10+2); speed smoothed `speed = 0.1·speed + 0.9·prevSpeed`. **[C]** thick 3, p=1 → 32.0 exact.

**v1 (`FUN_00e07330`)** **[O]**
- `pAvg = min(1, (P.p + Q.p)/2)`
- `dir = (atan2(P−Q) + atan2(Q−R))/2` (naive average of two wrapped angles)
- `speed = (|P−Q| + |Q−R|)/2 · scale · K`
- speed-thinning for tools in mask 0x81900b (0,1,3,12,15,16,23 → effective here 0,1,3,12): `pAvg *= clamp(1 − (speed/scale)/100, 0.5, 1)`.
- width (then `if width ≤ 2: width = 2` — v1 minimum 2 px):
  - **0/12 Paintbrush**: `p' = max(0.25, pAvg)`; `(a,b) = flag ? (4.5,4.5) : (5,10)`; `w = a·(tx²+ty²)² + b·p'^4.5`; `width = w<2 ? 2·thick : thick·w`; pressure byte = p'·255. **[C]** w/thick median 2.0.
  - **1 Pencil**: `width = (thick/1.5)·int(clamp((tilt⁴−0.5)·20·perp^3.5, 1.5, 40) + 1.5·pAvg)`.
  - **2 Ballpoint**: `th = thick>1 ? thick/1.35 : thick` (pAvg floored at 0.7 when thick≈1); `width = th·int(max(2, 3·pAvg))`.
  - **3 Marker**: `width = thick·int(clamp(min(4, 4pAvg²) + maxTilt⁶·perp^3.5·10 + 2.5, 2, 20))`.
  - **4 Fineliner / 17 Finelinerv2**: `width = 2·thick` **[C]** (stored u16 = 8·thick exactly, every point, all 13 347 lines).
  - **5/18 Highlighter**: `width = 30·thick` (fixed 30 when the bool arg is set) **[C]** hl-v2 thick 2.088 → 251 (=62.6·4).
  - **6/22 Eraser**: `width = 10·thick` (live caller passes flag=false); **7 SharpPencil**: `3·th` (th=thick/1.35 if >1); **8,10,11**: 4.
  - stored pressure byte = pAvg·255.

### Corpus vs. code notes
- Corpus fineliner/ballpoint/calligraphy points fit "incoming segment direction" (`atan2(P−Q)`, ~52–60 % within ±2) better than the v1 naive average; stored points appear to be a *subset* of filtered samples (gaps of 2–6 samples; when consecutive, speed/seg ≈ 2.97 and dir matches exactly) **[C]**. Speed is therefore not reproducible bit-exact from stored geometry; it is cosmetic (renderer uses width/pressure; speed only feeds live v1 thinning) **[I]**.
- Typical stored spacing (median per tool): fineliner 3.0, ballpoint 2.7, calligraphy 2.0, paintbrush 6.1 page units; p90 6–17 **[C]**.
- First point of a stroke: speed 0, dir 0, low pressure (4–30) **[C]**.

---

## 4. Synthesizer recipe (Go)

Given polyline path `pts []Vec2` (page units), tool, size∈{1,2,3}, pressure profile `p(t)`, tilt (default tx=ty≈0.35 rad ≈ natural hold):
1. Resample path at spacing `s` = 2.5–3.5 (fineliner/ballpoint), 2.0 (calligraphy), 6 (paintbrush). Optional ±10 % jitter for realism.
2. Pressure: ramp in over first 3–5 points from ~0.03→p, ramp out over last 2–3; apply EMA α=0.3.
3. For each point i (Q=i−1, R=i−2; Q=R=P at i=0):
   - v2 tools: `dir=atan2(P−Q)`, `speed=|P−Q|·scale` (scale=1); v1 tools (17, 18, 12): `dir` = incoming-segment angle (matches device corpus) — or the naive average for bit-faithful 3.29 emulation; `speed = mean(|P−Q|,|Q−R|)`.
   - width & pressure byte per §3 formulas with `thick = size/zoom` (zoom 1 → 1.0/2.0/3.0).
4. Encode with round-half-away + saturate: `speed·4→u16, width·4→u16, dir·255/2π→u8, p·255→u8`. Point 0: speed=0, dir=0.
5. Line value: tag1 tool, tag2 color (0 black; for highlighter/shader use 9 + tag8 ARGB from table), tag3 thickness f64, tag4 starting_length 0.0, tag5 points, tag6 timestamp id; tag7 only for moved items; tag8 only when color==9.

Quick per-tool constants (size s, zoom 1):
- Finelinerv2 17: width = 2s px → u16 = 8s; pressure free.
- Ballpointv2 15: th = s>1 ? s/1.35 : s; width = max(2,3p)·th.
- Pencilv2 14: width = (p+2+15f)·s, f from tilt (f=0 for tilt<30°).
- Markerv2 16: width = ((0.5p+0.5)·θ²·10+2.5)·s.
- Mechanical 13: width = 4·th; pressure byte ≥ 0.7·255.
- Calligraphy 21: width = max(1.5,(f·p·4.5+1)·s) smoothed 0.25/0.75; f from stroke-vs-nib angle.
- Highlighterv2 18: width = 30·s? (corpus: thick 1.0 → 30 px u16 120 ✓; thick 2.088 → 62.7 px u16 251 ✓), color 9 + ARGB ffffed75.
- Shader 23: width = (10s+2)·s(p); color 9 + ARGB.

---

## 5. Shapes (FW 3.29 has shape recognition)

- `src/xofm/libs/sceneview/src/shapedetector.cpp` (`analyze`, `detectPolygon`), `ShapesOverlay`, settings `shapeSnapEnabled`/`EnableShapes`, gesture `devicesceneview/src/drawandholdgesture.cpp` ("Line accepted as a shape", "Line accepted as a straight line", "Line rejected as a shape") **[O]**.
- `sceneview::ShapeGeometry::Type` = {0 Unknown, 1 Line, 2 Triangle, 3 Rectangle, 4 Ellipse, 5 Quad} (string table 0x12b781d) **[O]**.
- Detector `FUN_00404680` returns QVariantMap {type, name ("Straight Line", …), bounds, line, path, rotation}; needs ≥10 points; straight line if max deviation < 0.1·len (and length check 1.2·len); ellipse fit score > 0.9; rectangle > 0.95; polygon accepted if length ratio > 0.93; pre-simplifies with tolerance 0.1 **[O]**.
- **Storage: no shape item/block type exists** (block enum 0–15 has only Glyph/Group/Line/Text/Tombstone/Image items) **[O]** → recognized shapes are ordinary `CrdtLineItem`s with regenerated geometry **[C]**:
  - Circle: exactly **101 points, closed (p[100]==p[0]), uniform 3.6° step (100 segments), radius σ=0** — 4 instances **[C]**.
  - Ellipse: 64/84/110/58 segments (closed, uniform angle step 360/N, rotated axes) **[C]**.
  - Polygon (triangle/quad): closed, points at fixed arc-length step along edges (e.g. 19.08) **[C]**.
  - Per-point speed/width/dir/pressure are carried over (resampled) from the original hand-drawn stroke, not recomputed from the new geometry (dir ≠ tangent; pressure varies naturally) **[C]**. Same tool/color/thickness as the source stroke.
- To emit a "native" shape: generate the closed outline with N=100 segments for circles (360/N step, first point repeated at end), keep realistic pressure/speed variation along it, width per tool formula.
