package rm

import (
	"encoding/binary"
	"math"
)

// Encode serialises the file back to v6 bytes
func (f *File) Encode() []byte {
	out := []byte(V6Header)
	for _, b := range f.Blocks {
		out = appendBlock(out, b)
	}
	return out
}

func appendBlock(out []byte, b SceneBlock) []byte {
	w := &tagWriter{}
	info := b.Info()

	switch blk := b.(type) {
	case *RawBlock:
		w.raw(blk.Data)
	case *ConversionBlock:
		encodeConversion(w, blk)
	case *SceneTreeMoveBlock:
		encodeTreeMove(w, blk)
	case *SceneTreeNodeBlock:
		encodeTreeNode(w, blk)
	case *SceneItemBlock:
		encodeItem(w, blk)
	case *RootTextBlock:
		encodeRootText(w, blk)
	case *Uuid2IndexBlock:
		encodeUuid2Index(w, blk)
	case *PageStatsBlock:
		encodePageStats(w, blk)
	case *SceneInfoBlock:
		encodeSceneInfo(w, blk)
	case *SceneImagesTableBlock:
		encodeImagesTable(w, blk)
	}
	if _, raw := b.(*RawBlock); !raw {
		w.raw(info.Extra)
	}

	out = binary.LittleEndian.AppendUint32(out, uint32(len(w.b)))
	out = append(out, info.Unknown, info.MinVersion, info.CurVersion, byte(b.Type()))
	return append(out, w.b...)
}

// --- LWW helpers ---

func writeLwwID(w *tagWriter, idx uint64, v LwwValue[CrdtId]) {
	w.sub(idx, func(s *tagWriter) {
		s.tagID(1, v.Timestamp)
		s.tagID(2, v.Value)
	})
}

func writeLwwBool(w *tagWriter, idx uint64, v LwwValue[bool]) {
	w.sub(idx, func(s *tagWriter) {
		s.tagID(1, v.Timestamp)
		s.tagBool(2, v.Value)
	})
}

func writeLwwU8(w *tagWriter, idx uint64, v LwwValue[uint8]) {
	w.sub(idx, func(s *tagWriter) {
		s.tagID(1, v.Timestamp)
		s.tagU8(2, v.Value)
	})
}

func writeLwwF32(w *tagWriter, idx uint64, v LwwValue[float32]) {
	w.sub(idx, func(s *tagWriter) {
		s.tagID(1, v.Timestamp)
		s.tagF32(2, v.Value)
	})
}

func writeLwwString(w *tagWriter, idx uint64, v LwwValue[string]) {
	w.sub(idx, func(s *tagWriter) {
		s.tagID(1, v.Timestamp)
		writeString(s, 2, v.Value)
	})
}

func writeLwwSub[T any](w *tagWriter, idx uint64, v LwwValue[T], fn func(*tagWriter, T)) {
	w.sub(idx, func(s *tagWriter) {
		s.tagID(1, v.Timestamp)
		s.sub(2, func(vs *tagWriter) { fn(vs, v.Value) })
	})
}

func writePairF64(s *tagWriter, p [2]float64) {
	s.f64(p[0])
	s.f64(p[1])
}

func writeString(w *tagWriter, idx uint64, str string) {
	writeStringFmt(w, idx, str, nil)
}

func writeStringFmt(w *tagWriter, idx uint64, str string, code *uint32) {
	w.sub(idx, func(s *tagWriter) {
		s.varuint(uint64(len(str)))
		s.u8(1) // is_ascii flag: always 1 on device files
		s.raw([]byte(str))
		s.optU32(2, code)
	})
}

// --- block encoders ---

func encodeConversion(w *tagWriter, b *ConversionBlock) {
	w.tagID(1, b.MigrationID)
	w.tagBool(2, b.IsDevice)
	w.optBool(3, b.Unknown3)
}

func encodeTreeMove(w *tagWriter, b *SceneTreeMoveBlock) {
	w.tagID(1, b.TreeID)
	w.tagID(2, b.NodeID)
	w.tagBool(3, b.IsUpdate)
	w.sub(4, func(s *tagWriter) { s.tagID(1, b.ParentID) })
}

func encodeTreeNode(w *tagWriter, b *SceneTreeNodeBlock) {
	w.tagID(1, b.NodeID)
	writeLwwString(w, 2, b.Label)
	writeLwwBool(w, 3, b.Visible)

	if b.LegacyAnchorID != nil {
		w.optID(4, b.LegacyAnchorID)
		w.optU8(5, b.LegacyAnchorType)
		w.optF32(6, b.LegacyAnchorThreshold)
		return
	}
	if b.AnchorID != nil {
		writeLwwID(w, 7, *b.AnchorID)
	}
	if b.AnchorType != nil {
		writeLwwU8(w, 8, *b.AnchorType)
	}
	if b.AnchorThreshold != nil {
		writeLwwF32(w, 9, *b.AnchorThreshold)
	}
	if b.AnchorOriginX != nil {
		writeLwwF32(w, 10, *b.AnchorOriginX)
	}
}

func encodeItem(w *tagWriter, b *SceneItemBlock) {
	w.tagID(1, b.ParentID)
	w.tagID(2, b.ItemID)
	w.tagID(3, b.LeftID)
	w.tagID(4, b.RightID)
	w.tagU32(5, b.DeletedLength)
	if b.Value == nil {
		return
	}

	w.sub(6, func(s *tagWriter) {
		s.u8(b.Value.ValueType())
		switch v := b.Value.(type) {
		case *LineValue:
			encodeLineValue(s, v, b.CurVersion)
		case *GroupValue:
			s.tagID(2, v.NodeID)
			s.raw(v.Extra)
		case *GlyphValue:
			encodeGlyphValue(s, v)
		case *ImageValue:
			encodeImageValue(s, v)
		case *RawValue:
			s.raw(v.Data)
		}
	})
}

func encodeLineValue(s *tagWriter, v *LineValue, version uint8) {
	s.tagU32(1, v.Tool)
	s.tagU32(2, v.Color)
	s.tagF64(3, v.ThicknessScale)
	s.tagF32(4, v.StartingLength)
	s.sub(5, func(ps *tagWriter) { encodePoints(ps, v.Points, version) })
	s.tagID(6, v.Timestamp)
	s.optID(7, v.MoveID)
	s.optU32(8, v.ARGB)
	s.optID(9, v.SourceID)
	s.raw(v.Extra)
}

func encodePoints(w *tagWriter, pts []Point, version uint8) {
	for _, p := range pts {
		w.f32(p.X)
		w.f32(p.Y)
		if version >= 2 {
			w.u16(p.Speed)
			w.u16(p.Width)
			w.u8(p.Direction)
			w.u8(p.Pressure)
			continue
		}
		w.f32(float32(p.Speed) / 4)
		w.f32(float32(float64(p.Direction) * 2 * math.Pi / 255))
		w.f32(float32(p.Width) / 4)
		w.f32(float32(p.Pressure) / 255)
	}
}

func encodeGlyphValue(s *tagWriter, v *GlyphValue) {
	s.optU32(2, v.Start)
	s.optU32(3, v.Length)
	s.tagU32(4, v.Color)
	writeString(s, 5, v.Text)
	s.sub(6, func(rs *tagWriter) {
		rs.varuint(uint64(len(v.Rects)))
		for _, r := range v.Rects {
			rs.f64(r.X)
			rs.f64(r.Y)
			rs.f64(r.W)
			rs.f64(r.H)
		}
	})
	s.optU32(7, v.ARGB7)
	s.optID(7, v.FirstID)
	s.optID(8, v.LastID)
	s.optU8(9, v.Tag9)
	s.optU32(10, v.ARGB)
	s.raw(v.Extra)
}

func encodeRootText(w *tagWriter, b *RootTextBlock) {
	w.tagID(1, b.BlockID)
	w.sub(2, func(vs *tagWriter) {
		vs.sub(1, func(ts *tagWriter) {
			ts.sub(1, func(seq *tagWriter) {
				seq.varuint(uint64(len(b.Items)))
				for _, it := range b.Items {
					seq.sub(0, func(is *tagWriter) {
						is.tagID(2, it.ItemID)
						is.tagID(3, it.LeftID)
						is.tagID(4, it.RightID)
						is.tagU32(5, it.DeletedLength)
						if it.Value != nil {
							writeStringFmt(is, 6, *it.Value, it.FormatCode)
						}
						is.raw(it.Extra)
					})
				}
			})
		})
		vs.sub(2, func(fs *tagWriter) {
			fs.sub(1, func(seq *tagWriter) {
				seq.varuint(uint64(len(b.Formats)))
				for _, f := range b.Formats {
					seq.rawID(f.CharID)
					seq.tagID(1, f.Timestamp)
					seq.sub(2, func(s *tagWriter) {
						s.u8(f.Prefix)
						s.u8(uint8(f.Style))
					})
				}
			})
		})
	})
	w.sub(3, func(s *tagWriter) {
		s.f64(b.PosX)
		s.f64(b.PosY)
	})
	w.tagF32(4, b.Width)
	if b.WidthLww != nil {
		w.sub(5, func(s *tagWriter) { writeLwwF32(s, 1, *b.WidthLww) })
	}
}

func encodeUuid2Index(w *tagWriter, b *Uuid2IndexBlock) {
	w.varuint(uint64(len(b.Authors)))
	for _, a := range b.Authors {
		w.sub(0, func(s *tagWriter) {
			s.varuint(16)
			s.raw(a.UUID[:])
			s.u16(a.Index)
		})
	}
}

func encodePageStats(w *tagWriter, b *PageStatsBlock) {
	w.tagU32(1, b.Loads)
	w.tagU32(2, b.Merges)
	w.tagU32(3, b.TextChars)
	w.tagU32(4, b.TextLines)
	w.optU32(5, b.KeyboardCount)
}

func encodeSceneInfo(w *tagWriter, b *SceneInfoBlock) {
	writeLwwID(w, 1, b.CurrentLayer)
	if b.BackgroundVisible != nil {
		writeLwwBool(w, 2, *b.BackgroundVisible)
	}
	if b.RootDocumentVisible != nil {
		writeLwwBool(w, 3, *b.RootDocumentVisible)
	}
	if b.PaperSize != nil {
		w.sub(5, func(s *tagWriter) {
			s.u32(b.PaperSize.A)
			s.u32(b.PaperSize.B)
		})
	}
	if b.ExtendedContentRect != nil {
		writeLwwSub(w, 6, *b.ExtendedContentRect, func(s *tagWriter, r Rect) {
			s.f64(r.X)
			s.f64(r.Y)
			s.f64(r.W)
			s.f64(r.H)
		})
	}
	if b.PaperSizeF != nil {
		w.sub(7, func(s *tagWriter) { writePairF64(s, *b.PaperSizeF) })
	}
	if b.LwwPaperSizeF != nil {
		writeLwwSub(w, 8, *b.LwwPaperSizeF, writePairF64)
	}
	if b.PreferredLayout != nil {
		writeLwwSub(w, 9, *b.PreferredLayout, func(s *tagWriter, v uint64) { s.varuint(v) })
	}
}

func encodeImageValue(s *tagWriter, v *ImageValue) {
	writeLwwSub(s, 1, v.ImageRef, func(w *tagWriter, u [16]byte) { w.raw(u[:]) })
	s.tagID(2, v.BoundsTimestamp)
	s.sub(3, func(w *tagWriter) {
		w.varuint(uint64(len(v.Vertices)))
		for _, f := range v.Vertices {
			w.f32(f)
		}
	})
	s.sub(4, func(w *tagWriter) {
		w.varuint(uint64(len(v.Indices)))
		for _, x := range v.Indices {
			w.u32(x)
		}
	})
	s.optID(5, v.MoveID)
	s.raw(v.Extra)
}

func encodeImagesTable(w *tagWriter, b *SceneImagesTableBlock) {
	w.sub(1, func(ts *tagWriter) {
		ts.varuint(uint64(len(b.Images)))
		for _, img := range b.Images {
			ts.sub(0, func(es *tagWriter) {
				es.raw(img.UUID[:])
				writeLwwString(es, 1, img.Ref)
				if img.Crop != nil {
					es.sub(2, func(cs *tagWriter) {
						cs.tagID(1, img.Crop.Timestamp)
						cs.sub(2, func(vs *tagWriter) {
							c := img.Crop.Value
							vs.tagBool(1, c != nil)
							if c != nil {
								vs.tagU32(2, uint32(c.X))
								vs.tagU32(3, uint32(c.Y))
								vs.tagU32(4, uint32(c.W))
								vs.tagU32(5, uint32(c.H))
							}
						})
					})
				}
				es.raw(img.Extra)
			})
		}
	})
}
