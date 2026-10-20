package rm

import "github.com/google/uuid"

// Page sizes in scene units, per device (SceneInfo.PaperSize)
var (
	PaperPro     = IntPair{1620, 2160}
	PaperProMove = IntPair{820, 1458}
	Remarkable2  = IntPair{1404, 1872}
)

// NewPage builds an empty page exactly as xochitl creates one: author
// table, conversion header, page stats, scene info, root + "Layer 1"
// tree nodes and the group item linking them (all with system author 0).
// The first object added by the author gets clock 16.
func NewPage(author uuid.UUID, paper IntPair) *File {
	w, h := float64(paper.A), float64(paper.B)
	paperF := [2]float64{w, h}
	visible := LwwValue[bool]{Value: true}

	return &File{Blocks: []SceneBlock{
		&Uuid2IndexBlock{
			BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 1},
			Authors:   []AuthorEntry{{UUID: [16]byte(author), Index: 1}},
		},
		&ConversionBlock{
			BlockInfo:   BlockInfo{MinVersion: 1, CurVersion: 1},
			MigrationID: CrdtId{1, 1},
			IsDevice:    true,
			Unknown3:    ptr(false),
		},
		&PageStatsBlock{
			BlockInfo:     BlockInfo{MinVersion: 0, CurVersion: 1},
			Loads:         1,
			KeyboardCount: ptr(uint32(0)),
		},
		&SceneInfoBlock{
			BlockInfo:           BlockInfo{MinVersion: 0, CurVersion: 1},
			BackgroundVisible:   &visible,
			RootDocumentVisible: &visible,
			PaperSize:           &paper,
			ExtendedContentRect: &LwwValue[Rect]{},
			PaperSizeF:          &paperF,
			LwwPaperSizeF:       &LwwValue[[2]float64]{Timestamp: CrdtId{0, 14}, Value: paperF},
			PreferredLayout:     &LwwValue[uint64]{Timestamp: CrdtId{0, 15}, Value: 2},
		},
		&SceneTreeMoveBlock{
			BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 1},
			TreeID:    Layer1NodeID,
			IsUpdate:  true,
			ParentID:  RootNodeID,
		},
		&SceneTreeNodeBlock{
			BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 2},
			NodeID:    RootNodeID,
			Visible:   visible,
		},
		&SceneTreeNodeBlock{
			BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 2},
			NodeID:    Layer1NodeID,
			Label:     LwwValue[string]{Timestamp: CrdtId{0, 12}, Value: "Layer 1"},
			Visible:   visible,
		},
		&SceneItemBlock{
			BlockInfo: BlockInfo{MinVersion: 1, CurVersion: 1},
			BlockType: BlockCrdtGroupItem,
			ParentID:  RootNodeID,
			ItemID:    CrdtId{0, 13},
			Value:     &GroupValue{NodeID: Layer1NodeID},
		},
	}}
}

func ptr[T any](v T) *T { return &v }

// x500Namespace is RFC 4122 NameSpace_X500, used by xochitl for author ids
var x500Namespace = uuid.MustParse("6ba7b814-9dad-11d1-80b4-00c04fd430c8")

// DeviceAuthorUUID derives the author uuid xochitl writes for a device:
// UUIDv5(NameSpace_X500, serial) (xochitl FUN_008cb170, setAuthorId).
// e.g. "RM02A00525800ZZ" -> d28f74d6-2b6c-53b0-88ca-733edf294fa5
func DeviceAuthorUUID(serial string) uuid.UUID {
	return uuid.NewSHA1(x500Namespace, []byte(serial))
}
