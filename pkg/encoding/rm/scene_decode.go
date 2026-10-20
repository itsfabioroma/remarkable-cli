package rm

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Decode parses a complete v6 .rm file into typed blocks.
// Blocks that fail typed parsing are kept as RawBlock so the file
// still round-trips byte-for-byte.
func Decode(data []byte) (*File, error) {
	if len(data) < len(V6Header) || string(data[:len(V6Header)]) != V6Header {
		return nil, fmt.Errorf("not a v6 .rm file")
	}

	f := &File{}
	pos := len(V6Header)
	for pos < len(data) {
		if pos+8 > len(data) {
			return f, fmt.Errorf("truncated block header at %d", pos)
		}
		n := int(binary.LittleEndian.Uint32(data[pos:]))
		info := BlockInfo{Unknown: data[pos+4], MinVersion: data[pos+5], CurVersion: data[pos+6]}
		bt := BlockType(data[pos+7])
		start, end := pos+8, pos+8+n
		if end > len(data) {
			return f, fmt.Errorf("block at %d overruns file (%d > %d)", pos, end, len(data))
		}

		payload := data[start:end]
		blk, err := decodeBlock(bt, info, payload)
		if err != nil {
			blk = &RawBlock{BlockInfo: info, BlockType: bt, Data: append([]byte(nil), payload...)}
		}
		f.Blocks = append(f.Blocks, blk)
		pos = end
	}
	return f, nil
}

// DecodeStrict is Decode but fails on any block that is not fully understood
func DecodeStrict(data []byte) (*File, error) {
	f, err := Decode(data)
	if err != nil {
		return nil, err
	}
	for i, b := range f.Blocks {
		if rb, ok := b.(*RawBlock); ok {
			_, perr := decodeBlock(rb.BlockType, rb.BlockInfo, rb.Data)
			return f, fmt.Errorf("block %d (type %d): %v", i, rb.BlockType, perr)
		}
	}
	return f, nil
}

func decodeBlock(bt BlockType, info BlockInfo, payload []byte) (SceneBlock, error) {
	r := newTagReader(payload)
	var (
		blk SceneBlock
		err error
	)

	switch bt {
	case BlockConversion:
		blk, err = decodeConversion(r, info)
	case BlockSceneTreeMove:
		blk, err = decodeTreeMove(r, info)
	case BlockSceneTreeNode:
		blk, err = decodeTreeNode(r, info)
	case BlockCrdtGlyphItem, BlockCrdtGroupItem, BlockCrdtLineItem, BlockCrdtTombstone, BlockCrdtImageItem:
		blk, err = decodeItem(r, bt, info)
	case BlockRootTextBlock:
		blk, err = decodeRootText(r, info)
	case BlockUuid2Index:
		blk, err = decodeUuid2Index(r, info)
	case BlockPageStats:
		blk, err = decodePageStats(r, info)
	case BlockSceneInfoBlock:
		blk, err = decodeSceneInfo(r, info)
	case BlockSceneImagesTable:
		blk, err = decodeImagesTable(r, info)
	default:
		return nil, fmt.Errorf("unsupported block type %d", bt)
	}
	if err != nil {
		return nil, err
	}

	// xochitl keeps trailing bytes it does not understand (FUN_00d0e120)
	blk.Info().Extra = r.rest()
	return blk, nil
}

// --- LWW helpers: sub-block { 1: ID timestamp, 2: value } ---

func readLwwID(r *tagReader, idx uint64) (LwwValue[CrdtId], error) {
	var v LwwValue[CrdtId]
	s, err := r.sub(idx)
	if err != nil {
		return v, err
	}
	if v.Timestamp, err = s.tagID(1); err != nil {
		return v, err
	}
	if v.Value, err = s.tagID(2); err != nil {
		return v, err
	}
	return v, trailing(s)
}

func readLwwBool(r *tagReader, idx uint64) (LwwValue[bool], error) {
	var v LwwValue[bool]
	s, err := r.sub(idx)
	if err != nil {
		return v, err
	}
	if v.Timestamp, err = s.tagID(1); err != nil {
		return v, err
	}
	if v.Value, err = s.tagBool(2); err != nil {
		return v, err
	}
	return v, trailing(s)
}

func readLwwU8(r *tagReader, idx uint64) (LwwValue[uint8], error) {
	var v LwwValue[uint8]
	s, err := r.sub(idx)
	if err != nil {
		return v, err
	}
	if v.Timestamp, err = s.tagID(1); err != nil {
		return v, err
	}
	if v.Value, err = s.tagU8(2); err != nil {
		return v, err
	}
	return v, trailing(s)
}

func readLwwF32(r *tagReader, idx uint64) (LwwValue[float32], error) {
	var v LwwValue[float32]
	s, err := r.sub(idx)
	if err != nil {
		return v, err
	}
	if v.Timestamp, err = s.tagID(1); err != nil {
		return v, err
	}
	if v.Value, err = s.tagF32(2); err != nil {
		return v, err
	}
	return v, trailing(s)
}

func readLwwString(r *tagReader, idx uint64) (LwwValue[string], error) {
	var v LwwValue[string]
	s, err := r.sub(idx)
	if err != nil {
		return v, err
	}
	if v.Timestamp, err = s.tagID(1); err != nil {
		return v, err
	}
	if v.Value, err = readString(s, 2); err != nil {
		return v, err
	}
	return v, trailing(s)
}

// readLwwSub reads an LWW whose value is a tag-2 sub-block parsed by fn
func readLwwSub[T any](r *tagReader, idx uint64, fn func(*tagReader) (T, error)) (LwwValue[T], error) {
	var v LwwValue[T]
	s, err := r.sub(idx)
	if err != nil {
		return v, err
	}
	if v.Timestamp, err = s.tagID(1); err != nil {
		return v, err
	}
	vs, err := s.sub(2)
	if err != nil {
		return v, err
	}
	if v.Value, err = fn(vs); err != nil {
		return v, err
	}
	if err := trailing(vs); err != nil {
		return v, err
	}
	return v, trailing(s)
}

func readPairF64(s *tagReader) ([2]float64, error) {
	var p [2]float64
	p[0], _ = s.f64()
	var err error
	p[1], err = s.f64()
	return p, err
}

// readString reads sub-block { varuint len, u8 is_ascii, bytes }
func readString(r *tagReader, idx uint64) (string, error) {
	str, code, err := readStringFmt(r, idx)
	if err == nil && code != nil {
		err = fmt.Errorf("unexpected format code in string")
	}
	return str, err
}

// readStringFmt reads a string sub-block with an optional trailing
// tag-2 u32 (used by RootText items for inline format markers)
func readStringFmt(r *tagReader, idx uint64) (string, *uint32, error) {
	s, err := r.sub(idx)
	if err != nil {
		return "", nil, err
	}
	n, err := s.varuint()
	if err != nil {
		return "", nil, err
	}
	if _, err := s.u8(); err != nil { // is_ascii flag
		return "", nil, err
	}
	b, err := s.bytes(int(n))
	if err != nil {
		return "", nil, err
	}
	code, err := s.optU32(2)
	if err != nil {
		return "", nil, err
	}
	return string(b), code, trailing(s)
}

// trailing errors when a nested sub-block has unread bytes (strict nesting)
func trailing(s *tagReader) error {
	if s.remaining() != 0 {
		return fmt.Errorf("%d unread bytes in sub-block at %d", s.remaining(), s.pos)
	}
	return nil
}

// --- block decoders ---

func decodeConversion(r *tagReader, info BlockInfo) (*ConversionBlock, error) {
	b := &ConversionBlock{BlockInfo: info}
	var err error
	if b.MigrationID, err = r.tagID(1); err != nil {
		return nil, err
	}
	if b.IsDevice, err = r.tagBool(2); err != nil {
		return nil, err
	}
	if b.Unknown3, err = r.optBool(3); err != nil {
		return nil, err
	}
	return b, nil
}

func decodeTreeMove(r *tagReader, info BlockInfo) (*SceneTreeMoveBlock, error) {
	b := &SceneTreeMoveBlock{BlockInfo: info}
	var err error
	if b.TreeID, err = r.tagID(1); err != nil {
		return nil, err
	}
	if b.NodeID, err = r.tagID(2); err != nil {
		return nil, err
	}
	if b.IsUpdate, err = r.tagBool(3); err != nil {
		return nil, err
	}
	s, err := r.sub(4)
	if err != nil {
		return nil, err
	}
	if b.ParentID, err = s.tagID(1); err != nil {
		return nil, err
	}
	return b, trailing(s)
}

func decodeTreeNode(r *tagReader, info BlockInfo) (*SceneTreeNodeBlock, error) {
	b := &SceneTreeNodeBlock{BlockInfo: info}
	var err error
	if b.NodeID, err = r.tagID(1); err != nil {
		return nil, err
	}
	if b.Label, err = readLwwString(r, 2); err != nil {
		return nil, err
	}
	if b.Visible, err = readLwwBool(r, 3); err != nil {
		return nil, err
	}

	// legacy plain anchor (tags 4..6)
	if r.has(4) {
		if b.LegacyAnchorID, err = r.optID(4); err != nil {
			return nil, err
		}
		if b.LegacyAnchorType, err = r.optU8(5); err != nil {
			return nil, err
		}
		if b.LegacyAnchorThreshold, err = r.optF32(6); err != nil {
			return nil, err
		}
		return b, nil
	}

	if r.has(7) {
		v, err := readLwwID(r, 7)
		if err != nil {
			return nil, err
		}
		b.AnchorID = &v
	}
	if r.has(8) {
		v, err := readLwwU8(r, 8)
		if err != nil {
			return nil, err
		}
		b.AnchorType = &v
	}
	if r.has(9) {
		v, err := readLwwF32(r, 9)
		if err != nil {
			return nil, err
		}
		b.AnchorThreshold = &v
	}
	if r.has(10) {
		v, err := readLwwF32(r, 10)
		if err != nil {
			return nil, err
		}
		b.AnchorOriginX = &v
	}
	return b, nil
}

func decodeItem(r *tagReader, bt BlockType, info BlockInfo) (*SceneItemBlock, error) {
	b := &SceneItemBlock{BlockInfo: info, BlockType: bt}
	var err error
	if b.ParentID, err = r.tagID(1); err != nil {
		return nil, err
	}
	if b.ItemID, err = r.tagID(2); err != nil {
		return nil, err
	}
	if b.LeftID, err = r.tagID(3); err != nil {
		return nil, err
	}
	if b.RightID, err = r.tagID(4); err != nil {
		return nil, err
	}
	if b.DeletedLength, err = r.tagU32(5); err != nil {
		return nil, err
	}
	if !r.has(6) {
		return b, nil
	}

	s, err := r.sub(6)
	if err != nil {
		return nil, err
	}
	kind, err := s.u8()
	if err != nil {
		return nil, err
	}

	switch {
	case bt == BlockCrdtLineItem && kind == ValueLine:
		b.Value, err = decodeLineValue(s, info.CurVersion)
	case bt == BlockCrdtGroupItem && kind == ValueGroup:
		b.Value, err = decodeGroupValue(s)
	case bt == BlockCrdtGlyphItem && kind == ValueGlyph:
		b.Value, err = decodeGlyphValue(s)
	case bt == BlockCrdtImageItem && kind == ValueImage:
		b.Value, err = decodeImageValue(s)
	default:
		b.Value = &RawValue{Kind: kind, Data: s.rest()}
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

func decodeLineValue(s *tagReader, version uint8) (*LineValue, error) {
	v := &LineValue{}
	var err error
	if v.Tool, err = s.tagU32(1); err != nil {
		return nil, err
	}
	if v.Color, err = s.tagU32(2); err != nil {
		return nil, err
	}
	if v.ThicknessScale, err = s.tagF64(3); err != nil {
		return nil, err
	}
	if v.StartingLength, err = s.tagF32(4); err != nil {
		return nil, err
	}

	ps, err := s.sub(5)
	if err != nil {
		return nil, err
	}
	if v.Points, err = decodePoints(ps, version); err != nil {
		return nil, err
	}

	if v.Timestamp, err = s.tagID(6); err != nil {
		return nil, err
	}
	if v.MoveID, err = s.optID(7); err != nil {
		return nil, err
	}
	if v.ARGB, err = s.optU32(8); err != nil {
		return nil, err
	}
	if v.SourceID, err = s.optID(9); err != nil {
		return nil, err
	}
	v.Extra = s.rest()
	return v, nil
}

// point sizes: v1 = 6 x f32, v2 = x,y f32 + speed,width u16 + direction,pressure u8
const (
	pointSizeV1 = 24
	pointSizeV2 = 14
)

func decodePoints(s *tagReader, version uint8) ([]Point, error) {
	size := pointSizeV2
	if version < 2 {
		size = pointSizeV1
	}
	n := s.remaining()
	if n%size != 0 {
		return nil, fmt.Errorf("point data %d not a multiple of %d", n, size)
	}

	pts := make([]Point, 0, n/size)
	for s.remaining() > 0 {
		var p Point
		x, _ := s.f32()
		y, _ := s.f32()
		p.X, p.Y = x, y
		if size == pointSizeV2 {
			p.Speed, _ = s.u16()
			p.Width, _ = s.u16()
			p.Direction, _ = s.u8()
			p.Pressure, _ = s.u8()
		} else {
			// v1 floats, scaled like the v2 integer fields
			speed, _ := s.f32()
			dir, _ := s.f32()
			width, _ := s.f32()
			pressure, _ := s.f32()
			p.Speed = uint16(math.Round(float64(speed) * 4))
			p.Direction = uint8(math.Round(float64(dir) * 255 / (2 * math.Pi)))
			p.Width = uint16(math.Round(float64(width) * 4))
			p.Pressure = uint8(math.Round(float64(pressure) * 255))
		}
		pts = append(pts, p)
	}
	return pts, nil
}

func decodeGroupValue(s *tagReader) (*GroupValue, error) {
	v := &GroupValue{}
	var err error
	if v.NodeID, err = s.tagID(2); err != nil {
		return nil, err
	}
	v.Extra = s.rest()
	return v, nil
}

func decodeGlyphValue(s *tagReader) (*GlyphValue, error) {
	v := &GlyphValue{}
	var err error
	if v.Start, err = s.optU32(2); err != nil {
		return nil, err
	}
	if v.Length, err = s.optU32(3); err != nil {
		return nil, err
	}
	if v.Color, err = s.tagU32(4); err != nil {
		return nil, err
	}
	if v.Text, err = readString(s, 5); err != nil {
		return nil, err
	}

	rs, err := s.sub(6)
	if err != nil {
		return nil, err
	}
	n, err := rs.varuint()
	if err != nil {
		return nil, err
	}
	for i := uint64(0); i < n; i++ {
		var rc Rect
		rc.X, _ = rs.f64()
		rc.Y, _ = rs.f64()
		rc.W, _ = rs.f64()
		if rc.H, err = rs.f64(); err != nil {
			return nil, err
		}
		v.Rects = append(v.Rects, rc)
	}
	if err := trailing(rs); err != nil {
		return nil, err
	}

	if i, t, ok := s.peekTag(); ok && i == 7 {
		if t == TagID {
			v.FirstID, err = s.optID(7)
		} else {
			v.ARGB7, err = s.optU32(7)
		}
		if err != nil {
			return nil, err
		}
	}
	if v.LastID, err = s.optID(8); err != nil {
		return nil, err
	}
	if v.Tag9, err = s.optU8(9); err != nil {
		return nil, err
	}
	if v.ARGB, err = s.optU32(10); err != nil {
		return nil, err
	}
	v.Extra = s.rest()
	return v, nil
}

func decodeRootText(r *tagReader, info BlockInfo) (*RootTextBlock, error) {
	b := &RootTextBlock{BlockInfo: info}
	var err error
	if b.BlockID, err = r.tagID(1); err != nil {
		return nil, err
	}

	// 2: { 1: { 1: <text sequence> }, 2: { 1: <format sequence> } }
	vs, err := r.sub(2)
	if err != nil {
		return nil, err
	}
	ts, err := vs.sub(1)
	if err != nil {
		return nil, err
	}
	seq, err := ts.sub(1)
	if err != nil {
		return nil, err
	}
	if b.Items, err = decodeTextItems(seq); err != nil {
		return nil, err
	}
	if err := trailing(ts); err != nil {
		return nil, err
	}

	fs, err := vs.sub(2)
	if err != nil {
		return nil, err
	}
	fseq, err := fs.sub(1)
	if err != nil {
		return nil, err
	}
	if b.Formats, err = decodeTextFormats(fseq); err != nil {
		return nil, err
	}
	if err := trailing(fs); err != nil {
		return nil, err
	}
	if err := trailing(vs); err != nil {
		return nil, err
	}

	// 3: { x f64, y f64 }
	ps, err := r.sub(3)
	if err != nil {
		return nil, err
	}
	b.PosX, _ = ps.f64()
	if b.PosY, err = ps.f64(); err != nil {
		return nil, err
	}
	if err := trailing(ps); err != nil {
		return nil, err
	}

	if b.Width, err = r.tagF32(4); err != nil {
		return nil, err
	}
	if r.has(5) {
		s, err := r.sub(5)
		if err != nil {
			return nil, err
		}
		v, err := readLwwF32(s, 1)
		if err != nil {
			return nil, err
		}
		if err := trailing(s); err != nil {
			return nil, err
		}
		b.WidthLww = &v
	}
	return b, nil
}

func decodeTextItems(s *tagReader) ([]TextItemCrdt, error) {
	n, err := s.varuint()
	if err != nil {
		return nil, err
	}
	items := make([]TextItemCrdt, 0, n)
	for i := uint64(0); i < n; i++ {
		is, err := s.sub(0)
		if err != nil {
			return nil, err
		}
		var it TextItemCrdt
		if it.ItemID, err = is.tagID(2); err != nil {
			return nil, err
		}
		if it.LeftID, err = is.tagID(3); err != nil {
			return nil, err
		}
		if it.RightID, err = is.tagID(4); err != nil {
			return nil, err
		}
		if it.DeletedLength, err = is.tagU32(5); err != nil {
			return nil, err
		}
		if is.has(6) {
			str, code, err := readStringFmt(is, 6)
			if err != nil {
				return nil, err
			}
			it.Value, it.FormatCode = &str, code
		}
		it.Extra = is.rest()
		items = append(items, it)
	}
	return items, trailing(s)
}

func decodeTextFormats(s *tagReader) ([]TextFormat, error) {
	n, err := s.varuint()
	if err != nil {
		return nil, err
	}
	out := make([]TextFormat, 0, n)
	for i := uint64(0); i < n; i++ {
		var tf TextFormat
		if tf.CharID, err = s.rawID(); err != nil {
			return nil, err
		}
		if tf.Timestamp, err = s.tagID(1); err != nil {
			return nil, err
		}
		vs, err := s.sub(2)
		if err != nil {
			return nil, err
		}
		if tf.Prefix, err = vs.u8(); err != nil {
			return nil, err
		}
		st, err := vs.u8()
		if err != nil {
			return nil, err
		}
		tf.Style = ParagraphStyle(st)
		if err := trailing(vs); err != nil {
			return nil, err
		}
		out = append(out, tf)
	}
	return out, trailing(s)
}

func decodeUuid2Index(r *tagReader, info BlockInfo) (*Uuid2IndexBlock, error) {
	b := &Uuid2IndexBlock{BlockInfo: info}
	n, err := r.varuint()
	if err != nil {
		return nil, err
	}
	for i := uint64(0); i < n; i++ {
		s, err := r.sub(0)
		if err != nil {
			return nil, err
		}
		ul, err := s.varuint()
		if err != nil {
			return nil, err
		}
		if ul != 16 {
			return nil, fmt.Errorf("uuid length %d", ul)
		}
		raw, err := s.bytes(16)
		if err != nil {
			return nil, err
		}
		var e AuthorEntry
		copy(e.UUID[:], raw)
		if e.Index, err = s.u16(); err != nil {
			return nil, err
		}
		if err := trailing(s); err != nil {
			return nil, err
		}
		b.Authors = append(b.Authors, e)
	}
	return b, nil
}

func decodePageStats(r *tagReader, info BlockInfo) (*PageStatsBlock, error) {
	b := &PageStatsBlock{BlockInfo: info}
	var err error
	if b.Loads, err = r.tagU32(1); err != nil {
		return nil, err
	}
	if b.Merges, err = r.tagU32(2); err != nil {
		return nil, err
	}
	if b.TextChars, err = r.tagU32(3); err != nil {
		return nil, err
	}
	if b.TextLines, err = r.tagU32(4); err != nil {
		return nil, err
	}
	if b.KeyboardCount, err = r.optU32(5); err != nil {
		return nil, err
	}
	return b, nil
}

func decodeSceneInfo(r *tagReader, info BlockInfo) (*SceneInfoBlock, error) {
	b := &SceneInfoBlock{BlockInfo: info}
	var err error
	if b.CurrentLayer, err = readLwwID(r, 1); err != nil {
		return nil, err
	}
	if r.has(2) {
		v, err := readLwwBool(r, 2)
		if err != nil {
			return nil, err
		}
		b.BackgroundVisible = &v
	}
	if r.has(3) {
		v, err := readLwwBool(r, 3)
		if err != nil {
			return nil, err
		}
		b.RootDocumentVisible = &v
	}
	if r.has(5) {
		s, err := r.sub(5)
		if err != nil {
			return nil, err
		}
		var p IntPair
		p.A, _ = s.u32()
		if p.B, err = s.u32(); err != nil {
			return nil, err
		}
		if err := trailing(s); err != nil {
			return nil, err
		}
		b.PaperSize = &p
	}
	if r.has(6) {
		v, err := readLwwSub(r, 6, func(s *tagReader) (Rect, error) {
			var rc Rect
			rc.X, _ = s.f64()
			rc.Y, _ = s.f64()
			rc.W, _ = s.f64()
			var err error
			rc.H, err = s.f64()
			return rc, err
		})
		if err != nil {
			return nil, err
		}
		b.ExtendedContentRect = &v
	}
	if r.has(7) {
		s, err := r.sub(7)
		if err != nil {
			return nil, err
		}
		var p [2]float64
		p[0], _ = s.f64()
		if p[1], err = s.f64(); err != nil {
			return nil, err
		}
		if err := trailing(s); err != nil {
			return nil, err
		}
		b.PaperSizeF = &p
	}
	if r.has(8) {
		v, err := readLwwSub(r, 8, readPairF64)
		if err != nil {
			return nil, err
		}
		b.LwwPaperSizeF = &v
	}
	if r.has(9) {
		v, err := readLwwSub(r, 9, func(s *tagReader) (uint64, error) { return s.varuint() })
		if err != nil {
			return nil, err
		}
		b.PreferredLayout = &v
	}
	return b, nil
}

func readUUID(s *tagReader) ([16]byte, error) {
	var u [16]byte
	b, err := s.bytes(16)
	copy(u[:], b)
	return u, err
}

func decodeImageValue(s *tagReader) (*ImageValue, error) {
	v := &ImageValue{}
	var err error
	if v.ImageRef, err = readLwwSub(s, 1, readUUID); err != nil {
		return nil, err
	}
	if v.BoundsTimestamp, err = s.tagID(2); err != nil {
		return nil, err
	}

	vs, err := s.sub(3)
	if err != nil {
		return nil, err
	}
	n, err := vs.varuint()
	if err != nil {
		return nil, err
	}
	for i := uint64(0); i < n; i++ {
		f, err := vs.f32()
		if err != nil {
			return nil, err
		}
		v.Vertices = append(v.Vertices, f)
	}
	if err := trailing(vs); err != nil {
		return nil, err
	}

	is, err := s.sub(4)
	if err != nil {
		return nil, err
	}
	if n, err = is.varuint(); err != nil {
		return nil, err
	}
	for i := uint64(0); i < n; i++ {
		x, err := is.u32()
		if err != nil {
			return nil, err
		}
		v.Indices = append(v.Indices, x)
	}
	if err := trailing(is); err != nil {
		return nil, err
	}

	if v.MoveID, err = s.optID(5); err != nil {
		return nil, err
	}
	v.Extra = s.rest()
	return v, nil
}

func decodeImagesTable(r *tagReader, info BlockInfo) (*SceneImagesTableBlock, error) {
	b := &SceneImagesTableBlock{BlockInfo: info}
	ts, err := r.sub(1)
	if err != nil {
		return nil, err
	}
	n, err := ts.varuint()
	if err != nil {
		return nil, err
	}
	for i := uint64(0); i < n; i++ {
		_, t, ok := ts.peekTag()
		if !ok || t != TagLength4 {
			return nil, fmt.Errorf("bad image entry")
		}
		idx, _, _ := ts.peekTag()
		es, err := ts.sub(idx)
		if err != nil {
			return nil, err
		}
		var img SceneImage
		if img.UUID, err = readUUID(es); err != nil {
			return nil, err
		}
		if img.Ref, err = readLwwString(es, 1); err != nil {
			return nil, err
		}
		if es.has(2) {
			cs, err := es.sub(2)
			if err != nil {
				return nil, err
			}
			crop := LwwValue[*ImageCrop]{}
			if crop.Timestamp, err = cs.tagID(1); err != nil {
				return nil, err
			}
			if cs.has(2) {
				vs, err := cs.sub(2)
				if err != nil {
					return nil, err
				}
				has, err := vs.tagBool(1)
				if err != nil {
					return nil, err
				}
				if has {
					var c ImageCrop
					x, _ := vs.tagU32(2)
					y, _ := vs.tagU32(3)
					w, _ := vs.tagU32(4)
					h, err := vs.tagU32(5)
					if err != nil {
						return nil, err
					}
					c.X, c.Y, c.W, c.H = int32(x), int32(y), int32(w), int32(h)
					crop.Value = &c
				}
				if err := trailing(vs); err != nil {
					return nil, err
				}
			}
			if err := trailing(cs); err != nil {
				return nil, err
			}
			img.Crop = &crop
		}
		img.Extra = es.rest()
		b.Images = append(b.Images, img)
	}
	if err := trailing(ts); err != nil {
		return nil, err
	}
	return b, nil
}
