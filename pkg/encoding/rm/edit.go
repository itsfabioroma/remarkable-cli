package rm

import (
	"fmt"

	"github.com/google/uuid"
)

// edit.go: CRDT-aware editing of a decoded page, mirroring how xochitl
// itself appends content:
//   - every new object gets CrdtId{author, clock} where author is this
//     writer's index in the Uuid2Index table and clock = max counter in
//     the file + 1 (deleted runs [id, id+deletedLength) count as used)
//   - a stroke appended to a layer links LeftID = previous last item of
//     that layer's sequence, RightID = 0:0 (end of sequence)
//   - the block is placed right after that previous item, so the file
//     keeps the device's per-layer grouping

// Well-known ids on every device page
var (
	RootNodeID   = CrdtId{0, 1}  // scene root
	Layer1NodeID = CrdtId{0, 11} // "Layer 1"
)

// AuthorIndex returns the file-local index for uuid, adding it to the
// Uuid2Index block when missing
func (f *File) AuthorIndex(u uuid.UUID) uint8 {
	tbl := f.uuidTable()
	var max uint16
	for _, a := range tbl.Authors {
		if a.UUID == [16]byte(u) {
			return uint8(a.Index)
		}
		if a.Index > max {
			max = a.Index
		}
	}
	idx := max + 1
	tbl.Authors = append(tbl.Authors, AuthorEntry{UUID: [16]byte(u), Index: idx})
	return uint8(idx)
}

// AuthorUUID resolves a file-local author index
func (f *File) AuthorUUID(idx uint8) (uuid.UUID, bool) {
	for _, b := range f.Blocks {
		if t, ok := b.(*Uuid2IndexBlock); ok {
			for _, a := range t.Authors {
				if uint8(a.Index) == idx {
					return uuid.UUID(a.UUID), true
				}
			}
		}
	}
	return uuid.UUID{}, false
}

func (f *File) uuidTable() *Uuid2IndexBlock {
	for _, b := range f.Blocks {
		if t, ok := b.(*Uuid2IndexBlock); ok {
			return t
		}
	}
	// xochitl requires the uuid map to be the first block
	t := &Uuid2IndexBlock{BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 1}}
	f.Blocks = append([]SceneBlock{t}, f.Blocks...)
	return t
}

// MaxClock returns the largest CRDT counter used anywhere in the file
func (f *File) MaxClock() uint64 {
	var m uint64
	see := func(ids ...CrdtId) {
		for _, id := range ids {
			if id.Part2 > m {
				m = id.Part2
			}
		}
	}
	for _, b := range f.Blocks {
		switch x := b.(type) {
		case *ConversionBlock:
			see(x.MigrationID)
		case *SceneTreeMoveBlock:
			see(x.TreeID, x.NodeID, x.ParentID)
		case *SceneTreeNodeBlock:
			see(x.NodeID, x.Label.Timestamp, x.Visible.Timestamp)
			if x.AnchorID != nil {
				see(x.AnchorID.Timestamp, x.AnchorID.Value)
			}
			if x.AnchorType != nil {
				see(x.AnchorType.Timestamp)
			}
			if x.AnchorThreshold != nil {
				see(x.AnchorThreshold.Timestamp)
			}
			if x.AnchorOriginX != nil {
				see(x.AnchorOriginX.Timestamp)
			}
		case *SceneItemBlock:
			see(x.ParentID, x.ItemID, x.LeftID, x.RightID)
			if x.DeletedLength > 1 {
				see(CrdtId{x.ItemID.Part1, x.ItemID.Part2 + uint64(x.DeletedLength) - 1})
			}
			switch v := x.Value.(type) {
			case *LineValue:
				see(v.Timestamp)
				for _, id := range []*CrdtId{v.MoveID, v.SourceID} {
					if id != nil {
						see(*id)
					}
				}
			case *GroupValue:
				see(v.NodeID)
			case *GlyphValue:
				for _, id := range []*CrdtId{v.FirstID, v.LastID} {
					if id != nil {
						see(*id)
					}
				}
			case *ImageValue:
				see(v.ImageRef.Timestamp, v.BoundsTimestamp)
				if v.MoveID != nil {
					see(*v.MoveID)
				}
			}
		case *RootTextBlock:
			see(x.BlockID)
			if x.WidthLww != nil {
				see(x.WidthLww.Timestamp)
			}
			for _, tf := range x.Formats {
				see(tf.CharID, tf.Timestamp)
			}
			for _, it := range x.Items {
				see(it.ItemID)
				if it.DeletedLength > 1 {
					see(CrdtId{it.ItemID.Part1, it.ItemID.Part2 + uint64(it.DeletedLength) - 1})
				}
			}
		case *SceneInfoBlock:
			see(x.CurrentLayer.Timestamp, x.CurrentLayer.Value)
			for _, l := range []*LwwValue[bool]{x.BackgroundVisible, x.RootDocumentVisible} {
				if l != nil {
					see(l.Timestamp)
				}
			}
			if x.ExtendedContentRect != nil {
				see(x.ExtendedContentRect.Timestamp)
			}
			if x.LwwPaperSizeF != nil {
				see(x.LwwPaperSizeF.Timestamp)
			}
			if x.PreferredLayout != nil {
				see(x.PreferredLayout.Timestamp)
			}
		case *SceneImagesTableBlock:
			for _, img := range x.Images {
				see(img.Ref.Timestamp)
				if img.Crop != nil {
					see(img.Crop.Timestamp)
				}
			}
		}
	}
	return m
}

// Layer is a drawable layer of the page
type Layer struct {
	NodeID CrdtId
	Label  string
}

// Layers lists the page's layers in z-order (group items under the root)
func (f *File) Layers() []Layer {
	labels := map[CrdtId]string{}
	for _, b := range f.Blocks {
		if n, ok := b.(*SceneTreeNodeBlock); ok {
			labels[n.NodeID] = n.Label.Value
		}
	}
	var out []Layer
	for _, it := range f.sequence(RootNodeID) {
		if g, ok := it.Value.(*GroupValue); ok {
			out = append(out, Layer{NodeID: g.NodeID, Label: labels[g.NodeID]})
		}
	}
	return out
}

// CurrentLayer returns the layer selected in SceneInfo, or Layer 1
func (f *File) CurrentLayer() CrdtId {
	for _, b := range f.Blocks {
		if si, ok := b.(*SceneInfoBlock); ok && !si.CurrentLayer.Value.Zero() {
			return si.CurrentLayer.Value
		}
	}
	return Layer1NodeID
}

// sequence returns the items under parent in CRDT order
// (left/right linked list; ties keep file order)
func (f *File) sequence(parent CrdtId) []*SceneItemBlock {
	var items []*SceneItemBlock
	for _, b := range f.Blocks {
		if it, ok := b.(*SceneItemBlock); ok && it.ParentID == parent {
			items = append(items, it)
		}
	}
	return orderSequence(items)
}

// orderSequence resolves CRDT sequence order: each item sits after its
// LeftID and before its RightID. Resolved as a layered topological sort,
// ties broken by ascending CrdtId (verified against device files). Ids
// inside a compacted deleted run [id, id+len) resolve to that run.
func orderSequence(items []*SceneItemBlock) []*SceneItemBlock {
	byID := map[CrdtId]*SceneItemBlock{}
	for _, it := range items {
		for k := uint32(0); k < max(it.DeletedLength, 1); k++ {
			byID[CrdtId{it.ItemID.Part1, it.ItemID.Part2 + uint64(k)}] = it
		}
	}

	// deps[x] = set of nodes that must come before x; nil node = start/end
	type node = *SceneItemBlock
	start, end := &SceneItemBlock{}, &SceneItemBlock{}
	deps := map[node]map[node]bool{start: {}, end: {}}
	add := func(after, before node) {
		if after == before {
			return
		}
		if deps[after] == nil {
			deps[after] = map[node]bool{}
		}
		deps[after][before] = true
	}
	for _, it := range items {
		if deps[it] == nil {
			deps[it] = map[node]bool{}
		}
		left, right := start, end
		if !it.LeftID.Zero() {
			if l, ok := byID[it.LeftID]; ok {
				left = l
			}
		}
		if !it.RightID.Zero() {
			if r, ok := byID[it.RightID]; ok {
				right = r
			}
		}
		add(it, left)
		add(right, it)
	}

	var out []*SceneItemBlock
	for len(deps) > 0 {
		var ready []node
		for n, d := range deps {
			if len(d) == 0 {
				ready = append(ready, n)
			}
		}
		if len(ready) == 0 {
			// cycle: emit the rest by id to stay total
			for n := range deps {
				ready = append(ready, n)
			}
		}
		sortByID(ready)
		for _, n := range ready {
			if n != start && n != end {
				out = append(out, n)
			}
			delete(deps, n)
		}
		for _, d := range deps {
			for _, n := range ready {
				delete(d, n)
			}
		}
		if len(deps) == 1 && deps[end] != nil {
			break
		}
	}
	return out
}

func sortByID(ns []*SceneItemBlock) {
	less := func(a, b CrdtId) bool {
		if a.Part1 != b.Part1 {
			return a.Part1 < b.Part1
		}
		return a.Part2 < b.Part2
	}
	for i := 1; i < len(ns); i++ {
		for j := i; j > 0 && less(ns[j].ItemID, ns[j-1].ItemID); j-- {
			ns[j], ns[j-1] = ns[j-1], ns[j]
		}
	}
}

// Editor is an authoring session bound to one author uuid
type Editor struct {
	f      *File
	author uint8
	clock  uint64
}

// NewEditor binds an editing session to the page and author
func (f *File) NewEditor(author uuid.UUID) *Editor {
	return &Editor{f: f, author: f.AuthorIndex(author), clock: f.MaxClock()}
}

// NextID allocates a fresh CrdtId
func (w *Editor) NextID() CrdtId {
	w.clock++
	return CrdtId{w.author, w.clock}
}

// AddLine appends a stroke to the end of layer, returning its item id
func (w *Editor) AddLine(layer CrdtId, v *LineValue) (CrdtId, error) {
	if !w.f.hasLayer(layer) {
		return CrdtId{}, fmt.Errorf("layer %v not found", layer)
	}
	seq := w.f.sequence(layer)

	var left CrdtId
	if len(seq) > 0 {
		last := seq[len(seq)-1]
		left = last.ItemID
		if last.DeletedLength > 1 {
			left.Part2 += uint64(last.DeletedLength) - 1
		}
	}

	id := w.NextID()
	blk := &SceneItemBlock{
		BlockInfo: BlockInfo{MinVersion: 2, CurVersion: 2},
		BlockType: BlockCrdtLineItem,
		ParentID:  layer,
		ItemID:    id,
		LeftID:    left,
		Value:     v,
	}
	w.f.insertAfter(w.f.lastChild(layer), blk, layer)
	return id, nil
}

// lastChild is the last block in file order whose parent is parent
// (device files keep each parent's items in ascending id order)
func (f *File) lastChild(parent CrdtId) SceneBlock {
	var last SceneBlock
	for _, b := range f.Blocks {
		if it, ok := b.(*SceneItemBlock); ok && it.ParentID == parent {
			last = it
		}
	}
	return last
}

func (f *File) hasLayer(id CrdtId) bool {
	for _, l := range f.Layers() {
		if l.NodeID == id {
			return true
		}
	}
	return false
}

// insertAfter places blk right after anchor; with no anchor it goes after
// the layer's group item / tree node, or at the end of the file
func (f *File) insertAfter(anchor SceneBlock, blk SceneBlock, layer CrdtId) {
	pos := -1
	for i, b := range f.Blocks {
		if anchor != nil && b == anchor {
			pos = i
			break
		}
		if anchor == nil {
			if it, ok := b.(*SceneItemBlock); ok {
				if g, ok := it.Value.(*GroupValue); ok && g.NodeID == layer {
					pos = i
				}
			}
		}
	}
	if pos < 0 {
		// keep RootText last, like the device
		pos = len(f.Blocks) - 1
		for i, b := range f.Blocks {
			if _, ok := b.(*RootTextBlock); ok {
				pos = i - 1
				break
			}
		}
	}
	f.Blocks = append(f.Blocks, nil)
	copy(f.Blocks[pos+2:], f.Blocks[pos+1:])
	f.Blocks[pos+1] = blk
}

// AddLayer creates a new layer on top of the existing ones
func (w *Editor) AddLayer(label string) CrdtId {
	node := w.NextID()
	labelTS := w.NextID()

	tree := &SceneTreeMoveBlock{
		BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 1},
		TreeID:    node, IsUpdate: true, ParentID: RootNodeID,
	}
	tn := &SceneTreeNodeBlock{
		BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 2},
		NodeID:    node,
		Label:     LwwValue[string]{Timestamp: labelTS, Value: label},
		Visible:   LwwValue[bool]{Value: true},
	}

	seq := w.f.sequence(RootNodeID)
	var left CrdtId
	if len(seq) > 0 {
		left = seq[len(seq)-1].ItemID
	}
	anchor := w.f.lastChild(RootNodeID)
	group := &SceneItemBlock{
		BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 1},
		BlockType: BlockCrdtGroupItem,
		ParentID:  RootNodeID,
		ItemID:    w.NextID(),
		LeftID:    left,
		Value:     &GroupValue{NodeID: node},
	}

	// tree blocks go with the other tree blocks
	lastTree, lastNode := -1, -1
	for i, b := range w.f.Blocks {
		switch b.(type) {
		case *SceneTreeMoveBlock:
			lastTree = i
		case *SceneTreeNodeBlock:
			lastNode = i
		}
	}
	w.f.insertAt(lastNode+1, tn)
	w.f.insertAt(lastTree+1, tree)
	w.f.insertAfter(anchor, group, node)
	return node
}

func (f *File) insertAt(i int, blk SceneBlock) {
	if i < 0 || i > len(f.Blocks) {
		i = len(f.Blocks)
	}
	f.Blocks = append(f.Blocks, nil)
	copy(f.Blocks[i+1:], f.Blocks[i:])
	f.Blocks[i] = blk
}

// DeleteItem marks an item deleted the way xochitl does: the value is
// dropped and DeletedLength set to 1 (the id slot stays in the sequence)
func (f *File) DeleteItem(id CrdtId) bool {
	for _, b := range f.Blocks {
		if it, ok := b.(*SceneItemBlock); ok && it.ItemID == id && it.Value != nil {
			it.Value = nil
			it.DeletedLength = 1
			return true
		}
	}
	return false
}

// Items returns parent's items in visual (CRDT sequence) order
func (f *File) Items(parent CrdtId) []*SceneItemBlock { return f.sequence(parent) }

// PaperSize returns the page size from SceneInfo (Paper Pro if unset)
func (f *File) PaperSize() IntPair {
	for _, b := range f.Blocks {
		if si, ok := b.(*SceneInfoBlock); ok && si.PaperSize != nil {
			return *si.PaperSize
		}
	}
	return PaperPro
}
