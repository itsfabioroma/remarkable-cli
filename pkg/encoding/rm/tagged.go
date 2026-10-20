package rm

import (
	"encoding/binary"
	"fmt"
	"math"
)

// tagged.go: low-level tagged-field stream used by every v6 block.
//
// Wire model (matches xochitl's reader, FUN_00d0e080 & friends):
//   - a field starts with a varuint tag = (index << 4) | wireType
//   - fields are read in a fixed order; an optional field is "absent" when
//     the next tag's index does not match (reader rewinds, keeps default)
//   - wireType 0xC is a sub-block: u32 length, then nested fields
//   - bytes left in a block after the known fields are preserved verbatim

// tagReader reads tagged fields from a bounded byte range
type tagReader struct {
	b   []byte
	pos int
	end int
}

func newTagReader(b []byte) *tagReader {
	return &tagReader{b: b, end: len(b)}
}

func (r *tagReader) remaining() int { return r.end - r.pos }

func (r *tagReader) need(n int) error {
	if n < 0 || r.pos+n > r.end {
		return fmt.Errorf("need %d bytes at %d, have %d", n, r.pos, r.end-r.pos)
	}
	return nil
}

func (r *tagReader) u8() (uint8, error) {
	if err := r.need(1); err != nil {
		return 0, err
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}

func (r *tagReader) u16() (uint16, error) {
	if err := r.need(2); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint16(r.b[r.pos:])
	r.pos += 2
	return v, nil
}

func (r *tagReader) u32() (uint32, error) {
	if err := r.need(4); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint32(r.b[r.pos:])
	r.pos += 4
	return v, nil
}

func (r *tagReader) f32() (float32, error) {
	v, err := r.u32()
	return math.Float32frombits(v), err
}

func (r *tagReader) f64() (float64, error) {
	if err := r.need(8); err != nil {
		return 0, err
	}
	v := binary.LittleEndian.Uint64(r.b[r.pos:])
	r.pos += 8
	return math.Float64frombits(v), nil
}

func (r *tagReader) bytes(n int) ([]byte, error) {
	if err := r.need(n); err != nil {
		return nil, err
	}
	out := append([]byte(nil), r.b[r.pos:r.pos+n]...)
	r.pos += n
	return out, nil
}

func (r *tagReader) varuint() (uint64, error) {
	var v uint64
	var shift uint
	for {
		b, err := r.u8()
		if err != nil {
			return 0, err
		}
		v |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return v, nil
		}
		shift += 7
		if shift >= 64 {
			return 0, fmt.Errorf("varuint overflow at %d", r.pos)
		}
	}
}

// rawID reads an untagged CrdtId: varuint author index + varuint counter
// (xochitl FUN_00d11950; corpus authors always fit in one byte)
func (r *tagReader) rawID() (CrdtId, error) {
	a, err := r.varuint()
	if err != nil {
		return CrdtId{}, err
	}
	if a > 0xff {
		return CrdtId{}, fmt.Errorf("author index %d out of range", a)
	}
	c, err := r.varuint()
	return CrdtId{Part1: uint8(a), Part2: c}, err
}

// peekTag returns the next tag without consuming it
func (r *tagReader) peekTag() (idx uint64, t TagType, ok bool) {
	save := r.pos
	defer func() { r.pos = save }()
	if r.remaining() <= 0 {
		return 0, 0, false
	}
	v, err := r.varuint()
	if err != nil {
		return 0, 0, false
	}
	return v >> 4, TagType(v & 0xf), true
}

// has reports whether the next field has the given index
func (r *tagReader) has(idx uint64) bool {
	i, _, ok := r.peekTag()
	return ok && i == idx
}

// expect consumes a tag and checks index and wire type
func (r *tagReader) expect(idx uint64, t TagType) error {
	at := r.pos
	v, err := r.varuint()
	if err != nil {
		return err
	}
	if v>>4 != idx || TagType(v&0xf) != t {
		return fmt.Errorf("at %d: want tag %d/%#x, got %d/%#x", at, idx, t, v>>4, v&0xf)
	}
	return nil
}

func (r *tagReader) tagU8(idx uint64) (uint8, error) {
	if err := r.expect(idx, TagByte1); err != nil {
		return 0, err
	}
	return r.u8()
}

func (r *tagReader) tagBool(idx uint64) (bool, error) {
	v, err := r.tagU8(idx)
	return v != 0, err
}

func (r *tagReader) tagU32(idx uint64) (uint32, error) {
	if err := r.expect(idx, TagByte4); err != nil {
		return 0, err
	}
	return r.u32()
}

func (r *tagReader) tagF32(idx uint64) (float32, error) {
	v, err := r.tagU32(idx)
	return math.Float32frombits(v), err
}

func (r *tagReader) tagF64(idx uint64) (float64, error) {
	if err := r.expect(idx, TagByte8); err != nil {
		return 0, err
	}
	return r.f64()
}

func (r *tagReader) tagID(idx uint64) (CrdtId, error) {
	if err := r.expect(idx, TagID); err != nil {
		return CrdtId{}, err
	}
	return r.rawID()
}

// sub consumes a sub-block header and returns a reader scoped to its body.
// The parent reader is advanced past the whole sub-block.
func (r *tagReader) sub(idx uint64) (*tagReader, error) {
	if err := r.expect(idx, TagLength4); err != nil {
		return nil, err
	}
	n, err := r.u32()
	if err != nil {
		return nil, err
	}
	if err := r.need(int(n)); err != nil {
		return nil, err
	}
	s := &tagReader{b: r.b, pos: r.pos, end: r.pos + int(n)}
	r.pos += int(n)
	return s, nil
}

// rest returns any unread bytes (nil when fully consumed)
func (r *tagReader) rest() []byte {
	if r.pos >= r.end {
		return nil
	}
	out := append([]byte(nil), r.b[r.pos:r.end]...)
	r.pos = r.end
	return out
}

// optional helpers: read field only if the next tag index matches

func (r *tagReader) optU8(idx uint64) (*uint8, error) {
	if !r.has(idx) {
		return nil, nil
	}
	v, err := r.tagU8(idx)
	return &v, err
}

func (r *tagReader) optBool(idx uint64) (*bool, error) {
	if !r.has(idx) {
		return nil, nil
	}
	v, err := r.tagBool(idx)
	return &v, err
}

func (r *tagReader) optU32(idx uint64) (*uint32, error) {
	if !r.has(idx) {
		return nil, nil
	}
	v, err := r.tagU32(idx)
	return &v, err
}

func (r *tagReader) optF32(idx uint64) (*float32, error) {
	if !r.has(idx) {
		return nil, nil
	}
	v, err := r.tagF32(idx)
	return &v, err
}

func (r *tagReader) optID(idx uint64) (*CrdtId, error) {
	if !r.has(idx) {
		return nil, nil
	}
	v, err := r.tagID(idx)
	return &v, err
}

// --- writer ---

// tagWriter accumulates tagged fields
type tagWriter struct {
	b []byte
}

func (w *tagWriter) u8(v uint8) { w.b = append(w.b, v) }

func (w *tagWriter) u16(v uint16) { w.b = binary.LittleEndian.AppendUint16(w.b, v) }

func (w *tagWriter) u32(v uint32) { w.b = binary.LittleEndian.AppendUint32(w.b, v) }

func (w *tagWriter) f32(v float32) { w.u32(math.Float32bits(v)) }

func (w *tagWriter) f64(v float64) {
	w.b = binary.LittleEndian.AppendUint64(w.b, math.Float64bits(v))
}

func (w *tagWriter) raw(b []byte) { w.b = append(w.b, b...) }

func (w *tagWriter) varuint(v uint64) {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			w.b = append(w.b, c|0x80)
			continue
		}
		w.b = append(w.b, c)
		return
	}
}

func (w *tagWriter) tag(idx uint64, t TagType) { w.varuint(idx<<4 | uint64(t)) }

func (w *tagWriter) rawID(id CrdtId) {
	w.varuint(uint64(id.Part1))
	w.varuint(id.Part2)
}

func (w *tagWriter) tagU8(idx uint64, v uint8) {
	w.tag(idx, TagByte1)
	w.u8(v)
}

func (w *tagWriter) tagBool(idx uint64, v bool) {
	var b uint8
	if v {
		b = 1
	}
	w.tagU8(idx, b)
}

func (w *tagWriter) tagU32(idx uint64, v uint32) {
	w.tag(idx, TagByte4)
	w.u32(v)
}

func (w *tagWriter) tagF32(idx uint64, v float32) { w.tagU32(idx, math.Float32bits(v)) }

func (w *tagWriter) tagF64(idx uint64, v float64) {
	w.tag(idx, TagByte8)
	w.f64(v)
}

func (w *tagWriter) tagID(idx uint64, id CrdtId) {
	w.tag(idx, TagID)
	w.rawID(id)
}

// sub writes a length-prefixed sub-block whose body is produced by fn
func (w *tagWriter) sub(idx uint64, fn func(s *tagWriter)) {
	s := &tagWriter{}
	fn(s)
	w.tag(idx, TagLength4)
	w.u32(uint32(len(s.b)))
	w.raw(s.b)
}

func (w *tagWriter) optU8(idx uint64, v *uint8) {
	if v != nil {
		w.tagU8(idx, *v)
	}
}

func (w *tagWriter) optBool(idx uint64, v *bool) {
	if v != nil {
		w.tagBool(idx, *v)
	}
}

func (w *tagWriter) optU32(idx uint64, v *uint32) {
	if v != nil {
		w.tagU32(idx, *v)
	}
}

func (w *tagWriter) optF32(idx uint64, v *float32) {
	if v != nil {
		w.tagF32(idx, *v)
	}
}

func (w *tagWriter) optID(idx uint64, v *CrdtId) {
	if v != nil {
		w.tagID(idx, *v)
	}
}
