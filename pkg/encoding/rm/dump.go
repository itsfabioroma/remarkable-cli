package rm

import (
	"fmt"
	"io"
)

func (id CrdtId) String() string { return fmt.Sprintf("%d:%d", id.Part1, id.Part2) }

// Dump writes a human-readable summary of every block (debug aid)
func (f *File) Dump(w io.Writer) {
	for i, b := range f.Blocks {
		inf := b.Info()
		fmt.Fprintf(w, "%3d type=%-2d v%d/%d ", i, b.Type(), inf.MinVersion, inf.CurVersion)
		switch x := b.(type) {
		case *ConversionBlock:
			fmt.Fprintf(w, "Conversion id=%v device=%v u3=%v", x.MigrationID, x.IsDevice, deref(x.Unknown3))
		case *SceneTreeMoveBlock:
			fmt.Fprintf(w, "TreeMove tree=%v node=%v upd=%v parent=%v", x.TreeID, x.NodeID, x.IsUpdate, x.ParentID)
		case *SceneTreeNodeBlock:
			fmt.Fprintf(w, "TreeNode node=%v label=%q@%v vis=%v", x.NodeID, x.Label.Value, x.Label.Timestamp, x.Visible.Value)
			if x.AnchorID != nil {
				fmt.Fprintf(w, " anchor=%v type=%v thr=%v ox=%v", x.AnchorID.Value, x.AnchorType.Value, x.AnchorThreshold.Value, x.AnchorOriginX.Value)
			}
		case *SceneItemBlock:
			fmt.Fprintf(w, "Item parent=%v id=%v left=%v right=%v del=%d", x.ParentID, x.ItemID, x.LeftID, x.RightID, x.DeletedLength)
			switch v := x.Value.(type) {
			case *LineValue:
				fmt.Fprintf(w, " LINE tool=%d color=%d thick=%v start=%v n=%d ts=%v move=%v argb=%v", v.Tool, v.Color, v.ThicknessScale, v.StartingLength, len(v.Points), v.Timestamp, v.MoveID, hexp(v.ARGB))
			case *GroupValue:
				fmt.Fprintf(w, " GROUP node=%v", v.NodeID)
			case *GlyphValue:
				fmt.Fprintf(w, " GLYPH color=%d text=%q rects=%d", v.Color, v.Text, len(v.Rects))
			case *RawValue:
				fmt.Fprintf(w, " RAW kind=%d len=%d", v.Kind, len(v.Data))
			}
		case *RootTextBlock:
			fmt.Fprintf(w, "RootText items=%d formats=%d pos=(%v,%v) w=%v", len(x.Items), len(x.Formats), x.PosX, x.PosY, x.Width)
		case *Uuid2IndexBlock:
			for _, a := range x.Authors {
				fmt.Fprintf(w, "Author %d=%x ", a.Index, a.UUID)
			}
		case *PageStatsBlock:
			fmt.Fprintf(w, "PageStats %d %d %d %d %v", x.Loads, x.Merges, x.TextChars, x.TextLines, deref(x.KeyboardCount))
		case *SceneInfoBlock:
			fmt.Fprintf(w, "SceneInfo layer=%v@%v paper=%v ext=%v paperF=%v lwwPaperF=%v layout=%v", x.CurrentLayer.Value, x.CurrentLayer.Timestamp, deref(x.PaperSize), deref(x.ExtendedContentRect), deref(x.PaperSizeF), deref(x.LwwPaperSizeF), deref(x.PreferredLayout))
		case *RawBlock:
			fmt.Fprintf(w, "RAW len=%d", len(x.Data))
		}
		if len(inf.Extra) > 0 {
			fmt.Fprintf(w, " extra=%x", inf.Extra)
		}
		fmt.Fprintln(w)
	}
}

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

func hexp(p *uint32) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%08x", *p)
}
