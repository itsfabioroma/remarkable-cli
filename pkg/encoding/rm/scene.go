package rm

// scene.go: complete typed model of a v6 .rm ("lines") file.
//
// Block names follow xochitl's own block-type table (rodata pointer table
// at 0x194fa40 in fw 3.29: Conversion, SceneTreeMove, SceneTreeNode,
// CrdtGlyphItem, CrdtGroupItem, CrdtLineItem, CrdtTextItem, RootText,
// CrdtTombstoneItem, Uuid2Index, PageStats, Array, MigrationInfo, SceneInfo,
// SceneImagesTable, CrdtImageItem).

const (
	BlockConversion       BlockType = 0x00
	BlockSceneTreeMove    BlockType = 0x01
	BlockSceneTreeNode    BlockType = 0x02
	BlockCrdtGlyphItem    BlockType = 0x03
	BlockCrdtGroupItem    BlockType = 0x04
	BlockCrdtLineItem     BlockType = 0x05
	BlockCrdtTextItem     BlockType = 0x06
	BlockRootTextBlock    BlockType = 0x07
	BlockCrdtTombstone    BlockType = 0x08
	BlockUuid2Index       BlockType = 0x09
	BlockPageStats        BlockType = 0x0A
	BlockArray            BlockType = 0x0B
	BlockMigrationInfoV2  BlockType = 0x0C
	BlockSceneInfoBlock   BlockType = 0x0D
	BlockSceneImagesTable BlockType = 0x0E
	BlockCrdtImageItem    BlockType = 0x0F
)

// item value type bytes (first byte of a scene item's tag-6 sub-block)
const (
	ValueGlyph = 0x01
	ValueGroup = 0x02
	ValueLine  = 0x03
	ValueImage = 0x07
)

// File is a parsed .rm file: an ordered list of blocks
type File struct {
	Blocks []SceneBlock
}

// BlockInfo is the per-block envelope plus preserved trailing bytes
type BlockInfo struct {
	Unknown    uint8 // envelope byte 4, always 0 on real files
	MinVersion uint8
	CurVersion uint8
	Extra      []byte // unparsed trailing bytes, written back verbatim
}

// SceneBlock is any top-level block
type SceneBlock interface {
	Type() BlockType
	Info() *BlockInfo
}

func (b *BlockInfo) Info() *BlockInfo { return b }

// RawBlock keeps an unrecognised block byte-for-byte
type RawBlock struct {
	BlockInfo
	BlockType BlockType
	Data      []byte
}

func (b *RawBlock) Type() BlockType { return b.BlockType }

// ConversionBlock (type 0): migration marker written at file start
type ConversionBlock struct {
	BlockInfo
	MigrationID CrdtId
	IsDevice    bool
	Unknown3    *bool
}

func (*ConversionBlock) Type() BlockType { return BlockConversion }

// SceneTreeMoveBlock (type 1): declares a tree node and its parent
type SceneTreeMoveBlock struct {
	BlockInfo
	TreeID   CrdtId
	NodeID   CrdtId
	IsUpdate bool
	ParentID CrdtId
}

func (*SceneTreeMoveBlock) Type() BlockType { return BlockSceneTreeMove }

// SceneTreeNodeBlock (type 2): layer / group properties
type SceneTreeNodeBlock struct {
	BlockInfo
	NodeID  CrdtId
	Label   LwwValue[string]
	Visible LwwValue[bool]

	// legacy (pre-v2) plain anchor fields, tags 4..6
	LegacyAnchorID        *CrdtId
	LegacyAnchorType      *uint8
	LegacyAnchorThreshold *float32

	// v2 LWW anchor fields, tags 7..10
	AnchorID        *LwwValue[CrdtId]
	AnchorType      *LwwValue[uint8]
	AnchorThreshold *LwwValue[float32]
	AnchorOriginX   *LwwValue[float32]
}

func (*SceneTreeNodeBlock) Type() BlockType { return BlockSceneTreeNode }

// ItemValue is the payload of a CRDT scene item
type ItemValue interface {
	ValueType() uint8
}

// SceneItemBlock covers glyph(3), group(4), line(5), text(6), tombstone(8), image(15)
type SceneItemBlock struct {
	BlockInfo
	BlockType     BlockType
	ParentID      CrdtId
	ItemID        CrdtId
	LeftID        CrdtId
	RightID       CrdtId
	DeletedLength uint32
	Value         ItemValue // nil when deleted / tombstone
}

func (b *SceneItemBlock) Type() BlockType { return b.BlockType }

// LineValue is a stroke (CrdtLineItem value, type 3)
type LineValue struct {
	Tool           uint32
	Color          uint32
	ThicknessScale float64
	StartingLength float32
	Points         []Point
	Timestamp      CrdtId
	MoveID         *CrdtId // tag 7: set when the stroke was moved
	ARGB           *uint32 // tag 8: written by xochitl only when Color == 9
	SourceID       *CrdtId // tag 9: fw 3.x, written only when non-zero
	Extra          []byte
}

func (*LineValue) ValueType() uint8 { return ValueLine }

// GroupValue references a child tree node (CrdtGroupItem value, type 2)
type GroupValue struct {
	NodeID CrdtId
	Extra  []byte
}

func (*GroupValue) ValueType() uint8 { return ValueGroup }

// GlyphValue is a text highlight on a PDF/EPUB (CrdtGlyphItem value, type 1)
type GlyphValue struct {
	Start  *uint32
	Length *uint32
	Color  uint32
	Text   string
	Rects  []Rect
	// tag 7: older files store an ARGB u32 here, newer ones a CrdtId
	ARGB7   *uint32
	FirstID *CrdtId // tag 7 (ID form): first anchored text item
	LastID  *CrdtId // tag 8: last anchored text item
	Tag9    *uint8  // tag 9
	ARGB    *uint32 // tag 10: packed ARGB colour
	Extra   []byte
}

func (*GlyphValue) ValueType() uint8 { return ValueGlyph }

// RawValue keeps an unrecognised item value verbatim
type RawValue struct {
	Kind uint8
	Data []byte
}

func (v *RawValue) ValueType() uint8 { return v.Kind }

// TextItem is one element of the RootText CRDT character sequence
type TextItemCrdt struct {
	ItemID        CrdtId
	LeftID        CrdtId
	RightID       CrdtId
	DeletedLength uint32
	Value         *string
	FormatCode    *uint32 // tag 2 inside the value: inline format marker (empty string)
	Extra         []byte
}

// TextFormat sets the paragraph style starting at CharID
type TextFormat struct {
	CharID    CrdtId
	Timestamp CrdtId
	Prefix    uint8 // always 0x11 observed
	Style     ParagraphStyle
}

// RootTextBlock (type 7): the typed-text layer of a page
type RootTextBlock struct {
	BlockInfo
	BlockID  CrdtId
	Items    []TextItemCrdt
	Formats  []TextFormat
	PosX     float64
	PosY     float64
	Width    float32
	WidthLww *LwwValue[float32] // tag 5 { 1: LWW<f32> }, newer firmware
}

func (*RootTextBlock) Type() BlockType { return BlockRootTextBlock }

// AuthorEntry maps a uuid to the small author index used in CrdtIds
type AuthorEntry struct {
	UUID  [16]byte
	Index uint16
}

// Uuid2IndexBlock (type 9): author table
type Uuid2IndexBlock struct {
	BlockInfo
	Authors []AuthorEntry
}

func (*Uuid2IndexBlock) Type() BlockType { return BlockUuid2Index }

// PageStatsBlock (type 10)
type PageStatsBlock struct {
	BlockInfo
	Loads         uint32
	Merges        uint32
	TextChars     uint32
	TextLines     uint32
	KeyboardCount *uint32
}

func (*PageStatsBlock) Type() BlockType { return BlockPageStats }

// IntPair is a (width, height) pair
type IntPair struct{ A, B uint32 }

// SceneInfoBlock (type 13): page-level settings (xochitl FUN_00d13d40).
// Effective page size: LwwPaperSizeF if its timestamp is set, else
// PaperSizeF if positive, else PaperSize.
type SceneInfoBlock struct {
	BlockInfo
	CurrentLayer        LwwValue[CrdtId]
	BackgroundVisible   *LwwValue[bool]
	RootDocumentVisible *LwwValue[bool]
	PaperSize           *IntPair              // tag 5: (1620,2160) Paper Pro, (1404,1872) rM2
	ExtendedContentRect *LwwValue[Rect]       // tag 6: page area grown beyond the paper
	PaperSizeF          *[2]float64           // tag 7
	LwwPaperSizeF       *LwwValue[[2]float64] // tag 8
	PreferredLayout     *LwwValue[uint64]     // tag 9: varuint (0 or 2 seen)
}

func (*SceneInfoBlock) Type() BlockType { return BlockSceneInfoBlock }

// ImageValue is an inline image placed on the page (CrdtImageItem value,
// type 7; xochitl FUN_00d2dd10). Not seen in the wild yet: layout is from
// the binary. Vertices are (x, y, u, v) quads; xochitl requires exactly 4
// vertices with uv (0,0) (1,0) (1,1) (0,1) and 2 triangles forming a rectangle.
type ImageValue struct {
	ImageRef        LwwValue[[16]byte] // tag 1: key into SceneImagesTable
	BoundsTimestamp CrdtId             // tag 2
	Vertices        []float32          // tag 3
	Indices         []uint32           // tag 4
	MoveID          *CrdtId            // tag 5
	Extra           []byte
}

func (*ImageValue) ValueType() uint8 { return ValueImage }

// SceneImage is one entry of the page's image table
type SceneImage struct {
	UUID  [16]byte
	Ref   LwwValue[string]
	Crop  *LwwValue[*ImageCrop] // tag 2; inner nil = LWW set to "no rect"
	Extra []byte
}

// ImageCrop is an integer crop rectangle
type ImageCrop struct{ X, Y, W, H int32 }

// SceneImagesTableBlock (type 14): image resources referenced by image items
type SceneImagesTableBlock struct {
	BlockInfo
	Images []SceneImage
}

func (*SceneImagesTableBlock) Type() BlockType { return BlockSceneImagesTable }
