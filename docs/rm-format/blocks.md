# reMarkable v6 `.lines` — non-line block READ spec (xochitl fw 3.29.0.153)

Binary: `xochitl` sha256 9d6d844d…42dd4 (aarch64). Ghidra addrs (= objdump vaddr + 0x100000).
Evidence tags: **[O]** observed in decompile, **[C]** corroborated by corpus (106 files in scratchpad/dev/all), **[I]** inferred.

## 0. Wire primitives

| primitive | encoding | evidence |
|---|---|---|
| tag | LEB128 varuint `(index<<4)|type`; reader consumes ≤4 bytes (3rd byte unmasked bug; irrelevant for small idx). Types: 1=Byte1, 4=Byte4, 8=Byte8, 0xC=Length4, 0xF=ID | FUN_00d0e080 [O] |
| optional field | reader peeks tag; if index ≠ expected → rewinds, field left default. If index matches but type ≠ expected → hard error "Serialization type ({}) does not match…". Fields are read in **fixed ascending order**. | d00ad0, d03220 etc. [O] |
| Length4 subblock | u32 LE length, then payload; reader enforces nested limit ("Extracting length … exceeds the limit"). | cfeea0 [O] |
| **CrdtId** (type 0xF) | `author` = LEB128 varuint (NOT fixed u8; ≤~3 bytes), then `counter` = LEB128 varuint (≤10 bytes; if > 0xFFFFFFFFFFFF → 0). author is the *file-local* index, remapped through Uuid2Index to a global author. In-memory packed: counter (48 bits) | author<<48. Zero id = (0,0). | FUN_00d11950 [O]; corpus authors 0/1/2 fit in 1 byte [C] |
| string (inside a value subblock) | varuint `len`, u8 `encoding` (1 = UTF-8; any other value → logs "Utf type N is not handled. Skip", skips `encoding*len` bytes), then `len` bytes. | d01340 [O]; `07 01 'Layer 1'` [C] |
| trailing "extra" | every block (and most value subblocks) ends with FUN_00d0e120: any bytes between cursor and the block/subblock end are copied verbatim into an `extra` vector and kept (re-emitted on save) [I for re-emit]. | d0e120 [O] |
| unknown block | type >0xF or not handled by binary reader (6 CrdtTextItem, 11 Array, 12 MigrationInfo, also 0/9 if not at file start) → FUN_00cffc80 logs "Unknown block…" and stores the whole raw block (8-byte header + payload) for preservation. | cffc80 [O] |

### LWW<T> (Last-Write-Wins register)
`tag(N, 0xC)` u32 len { `tag(1,ID)` timestamp CrdtId ; `tag(2, T-wire)` value } [O d01b30/d01340/d00ef0/d03340, C]. Inner trailing bytes are NOT skipped (cursor just returns) — never write extra inside an LWW.

| Go name | value wire | reader |
|---|---|---|
| LwwBool | tag2 Byte1 (u8 0/1) | d01b30 → d01920 |
| LwwU8 | tag2 Byte1 | (inline, e.g. TreeNode tag8) |
| LwwF32 | tag2 Byte4 (f32 LE) | d00ef0 → d00ce0 |
| LwwID | tag2 ID | d03340 → d03220 |
| LwwString | tag2 0xC { string } | d01340 |
| LwwPointF64 | tag2 0xC { f64, f64 } (16 bytes) | d12600 |
| LwwVaruint | tag2 0xC { varuint } | SceneInfo tag9 |

## 1. Block header & file layout
Header: `"reMarkable .lines file, version=6"` + 10 spaces (43 bytes). Block: `u32 payloadLen, u8 0, u8 minVersion, u8 curVersion, u8 type` [C].

Block type names (rodata table @0x194fa40, relocations) [O]:
0 Conversion · 1 SceneTreeMove · 2 SceneTreeNode · 3 CrdtGlyphItem · 4 CrdtGroupItem · 5 CrdtLineItem · 6 CrdtTextItem · 7 RootText · 8 CrdtTombstoneItem · 9 Uuid2Index · 10 PageStats · 11 Array (JSON only) · 12 MigrationInfo (JSON/unknown in binary) · 13 SceneInfo · 14 SceneImagesTable · 15 CrdtImageItem.

Max supported versions (d03580 masks) [O]: types {1,3,4,8,9,10,13} → 1; {2,5,6,7,15} → 2; 14 → 3. Rule: if `minVersion > supported` **and** `curVersion > supported` → "Lines file is created with a higher version than supported", block skipped; otherwise read (forward-compatible, unknown tail goes to extra). Observed device writes: 0:(1,1) 1:(1,1) 2:(1,2) 3:(1,1) 4:(1,1) 5:(2,2) 7:(1,1) 8:(1,1) 9:(1,1) 10:(0,1) 13:(0,1) [C] (min,cur).

Order enforced by FUN_00d01d70 [O]: first block **should be Uuid2Index (9)** (else "File missing uuidmap"), then **Conversion (0)** (mandatory "conversion header"), then the loop (d03580) over all others. Corpus order: 9, 0, 10, 13, [1/2/4…], 5…, 7 [C].

## 2. Uuid2Index (9) — "AuthorIds"
Payload: varuint `count`; repeat count: `tag(any idx, 0xC)` u32 len { varuint `uuidLen` (must be 16, else "Expected {} bytes for UUID, got {}"), 16 raw bytes **memcpy'd into QUuid** (data1 u32 LE, data2 u16 LE, data3 u16 LE, data4[8] as-is), `u16 LE authorIndex` } [O d10f10 + f2a050 memcpy; C `01 0c 13000000 10 <16B> 0100`]. Corpus uses tag idx 0. Existing `formatUUIDFromLE` is correct.
Go: `type AuthorEntry struct{ UUID [16]byte; Index uint16 }`.

## 3. Conversion (0)  (rmscene "MigrationInfo")
JSON keys `migrationId`, `device` [O strings]. Read by d01d70 [O]:
| tag | wire | Go | notes |
|---|---|---|---|
| 1 | ID | MigrationID CrdtId | corpus (1,1) |
| 2 | Byte1 | IsDevice bool | 98/106 true |
| 3 | Byte1 | Unknown3 bool | 8 files: device=false,tag3=true [C] |
then extra.
Corpus: `1f 01 01 21 01 31 00` [C].

## 4. PageStats (10)  (rmscene "PageInfo")
Only the **first** PageStats block is parsed (later ones just increment merges) [O]. Tags 1..5 all Byte4 u32, then extra [O d03580 + C]. Names from JSON key order [O strings]:
1 Loads · 2 Merges · 3 TextChars · 4 TextLines · 5 KeyboardCount. (corpus e.g. 23,1,164,15,1) [C]

## 5. SceneTreeMove (1)  (rmscene "SceneTree")
FUN_00d12250 [O]:
| tag | wire | Go |
|---|---|---|
| 1 | ID | TreeID (node being placed) |
| 2 | ID | NodeID |
| 3 | Byte1 | IsUpdate bool |
| 4 | 0xC { tag1 ID ParentID ; optional tag2 0xC {raw, kept as extra} ; extra } | Parent |
then extra. Corpus: only 4/1 present [C].

## 6. SceneTreeNode (2) (from dispatcher d03580) [O,C]
1 ID NodeID · 2 LwwString Label · 3 LwwBool Visible ·
legacy branch if tag4 present & nonzero: 4 ID AnchorID(plain) · 5 Byte1 AnchorType · 6 Byte4 AnchorThreshold;
else new branch: 7 LwwID AnchorId · 8 LwwU8 AnchorMode (0xC{tag1 ID ts, tag2 Byte1}) · 9 LwwF32 AnchorThreshold · 10 LwwF32 AnchorInitialOriginX; then extra.
JSON names: anchorId, anchorMode, anchorThreshold, AnchorInitialOriginX [O].

## 7. SceneInfo (13)
FUN_00d13d40 [O]; JSON names in key order [O]; values [C]:
| tag | wire | Go | semantics / corpus |
|---|---|---|---|
| 1 | LwwID | CurrentLayer | current layer node id |
| 2 | LwwBool | BackgroundVisible | template visible |
| 3 | LwwBool | RootDocumentVisible | PDF/EPUB base visible |
| 4 | — | MaxWidth | name exists in JSON; **not read** by binary reader, never in corpus (obsolete) |
| 5 | 0xC { i32 w, i32 h } (raw, untagged) | PaperSize | (1404,1872) rM1/2, (1620,2160) Paper Pro, (820,1458) Paper Pro Move [C] |
| 6 | LWW { ts ; tag2 0xC {4×f64 x,y,w,h = 32 raw bytes} } | ExtendedContentRect | zeros/ts(0,0) normally; e.g. ts(1,15) (-1717,-468,3434,3433) [C] |
| 7 | 0xC { f64 w, f64 h } | PaperSizeF | (1404.0,1872.0) [C]; default (-1,-1) |
| 8 | LwwPointF64 | LwwPaperSizeF | |
| 9 | LWW { ts ; tag2 0xC { varuint } } | PreferredLayout | values 0 or 2 [C]; ts (0,14)/(0,15) |
then extra (stored @+0x88).
Effective page size rule [O]: if tag8 timestamp is zero → use tag7 if both >0, else tag5 ints if >0 (and timestamp set to 0).

## 8. RootText (7)
FUN_00da6db0 [O] + corpus decode [C]:
| tag | wire | Go |
|---|---|---|
| 1 | ID | BlockID (corpus (0,0)) |
| 2 | 0xC TextContent (FUN_00da6710) | see below |
| 3 | 0xC { f64 x, f64 y } | Position (JSON "position") e.g. (-468,234) |
| 4 | Byte4 f32 | TextWidthLegacy (JSON "textWidthLegacy") e.g. 936 |
| 5 | 0xC { tag1 LwwF32 Width ; extra } | Width (new; used if >0, else legacy tag4) |
then extra.

TextContent (tag2) [C, structure O in da6710]:
```
tag1 0xC {                       // text items
  tag1 0xC {                     // CrdtSequence
    varuint count
    repeat: tag0 0xC {           // CrdtSequenceItem
      tag2 ID  ItemID
      tag3 ID  LeftID
      tag4 ID  RightID
      tag5 Byte4 u32 DeletedLength
      [tag6 0xC { string }]      // present iff not deleted; string = varuint len, u8 enc(1), utf8
                                 // (rmscene also allows tag6 Byte4 = format code; not seen in corpus)
    }
  }
  extra
}
tag2 0xC {                       // formatting (FUN_00da19a0)
  tag1 0xC {
    varuint count
    repeat: CrdtId CharID (raw, untagged) ;
            tag1 ID Timestamp ;
            tag2 0xC { tag1 Byte1 ParagraphStyle }   // corpus `11 02`
  }
  extra
}
```
Corpus example: `1f0000 2c be000000 1c a1000000 1c 9c000000 01 0c 96000000 2f010f 3f0000 4f0000 54 00000000 6c 83000000 8001 01 <128B text> 2c 13000000 1c 0e000000 01 010f 1f018f01 2c 02000000 1102 3c10… 44 00006a44 5c 0d000000 1c 08000000 1f010e 24 00006a44`.

## 9. Scene item envelope (3,4,5,8,15) — for reference
d03580 LAB_00d03b00 + d11e10 [O,C]: 1 ID ParentID · 2 ID ItemID · 3 ID LeftID · 4 ID RightID · 5 Byte4 DeletedLength · [6 0xC Value { u8 valueType, fields… }] · extra. Value type bytes (factory cfe650): Line=3, Glyph=1, Group/Tombstone=2, Image=7. JSON names: parentId, skip?, left, right, deletedLength, node.

## 10. CrdtGlyphItem (3) value (type 0x01)
FUN_00d22a40 [O]; corpus [C]:
| tag | wire | Go | notes |
|---|---|---|---|
| 2 | Byte4 u32 | Start (optional) | char offset in PDF text |
| 3 | Byte4 u32 | Length | |
| 4 | Byte4 u32 | Color (PenColor enum; 9 = highlight) | |
| 5 | 0xC { string } | Text | |
| 6 | 0xC { varuint n; n × {f64 x, f64 y, f64 w, f64 h} } | Rects | |
| 7 | ID | FirstID (optional) | anchors to RootText CRDT chars (JSON "first"?) [I name] |
| 8 | ID | LastID (optional) | JSON "last" |
| 9 | Byte1 | IncludeLastID bool (optional) | JSON "includeLastId" |
| 10 | Byte4 u32 | ColorARGB | JSON "colorCode"; e.g. 0xFFFFED75 (`a4 01 75 ed ff ff`) [C] |
then extra. Note: tag10 is encoded as 2-byte tag varuint `a4 01`. The "0:1/55:f/1:8" entries in tags.py output were mis-parses of the type byte — not real tags.
Empty-value glyph blocks (17 bytes, no tag6, DeletedLength>0) are deleted glyphs [C].

## 11. CrdtImageItem (15) value (type 0x07)  — not in corpus
FUN_00d2dd10 [O]; JSON keys: imageRef, boundsTimestamp, vertices, indices, moveId [O]:
| tag | wire | Go |
|---|---|---|
| 1 | LWW { tag1 ID ts ; tag2 0xC { 16 bytes UUID } } | ImageRef (key into SceneImagesTable) |
| 2 | ID | BoundsTimestamp |
| 3 | 0xC { varuint n ; n × f32 } | Vertices — n % 4 == 0; each vertex = (x, y, u, v) |
| 4 | 0xC { varuint n ; n × u32 } | Indices (triangles) |
| 5 | ID | MoveID |
then extra.
Geometry validation strings [O]: "Expected 4 points and 2 triangles", "Points need to have text coordinates of (0, 0) (1, 0) (1, 1) and (0, 1)", "Provided triangles need to form a rectangle", "Opposing sides are not equal and parallel", "The rectangle does not have right angles". ⇒ write exactly 4 vertices (16 floats): TL(x0,y0,0,0) TR(x1,y0,1,0) BR(x1,y1,1,1) BL(x0,y1,0,1); indices e.g. [0,1,2, 0,2,3] [I order].
**UUID byte order here differs from Uuid2Index**: read as two u64 then byte-swapped such that wire bytes = RFC-4122 big-endian bytes **fully reversed** (wire[i] = rfc[15-i]) [I from bswap arithmetic in d2dd10 lines 154-166; verify on device].
Factory defaults (cfe650): 3 doubles = 1.0 (scale), QImage cache — runtime only.

## 12. SceneImagesTable (14, version ≤3) — not in corpus
FUN_00d166a0 → FUN_00d12b00 [O]:
```
tag1 0xC {
  varuint count
  repeat: tag(any,0xC) u32 len {
     16 bytes UUID   (same reversed byte order as ImageItem.ImageRef) [I]
     tag1 LwwString  Ref   (image resource name/path; exact meaning [I])
     [tag2 0xC {            // LWW<optional QRect>
        tag1 ID Timestamp
        [tag2 0xC { tag1 Byte1 HasRect ; if HasRect: tag2 Byte4 i32 X, tag3 i32 Y, tag4 i32 W, tag5 i32 H }]
     }]
     extra (kept per entry)
  }
}
extra
```
Entries keyed by UUID (QHash). Log string on failure: "Failed to integrate scene inline image table at position". Write min/cur version (1,3)? — unknown [I]; reader accepts cur≤3.

## 13. Not parsed by binary reader (preserved raw)
CrdtTextItem (6), Array (11), MigrationInfo (12): routed to unknown-block preservation [O d03580 LAB_00d03ba8]. Do not emit.

## Out of scope note
Line value reader is FUN_00d53850 (strings: "Unable to read all v1 points", "v2 points", "Number of points ({}) exceeds maximum", tags 1,2 via d51ed0 and 6,7,9 via d533d0) — tag 9 exists for lines (beyond rmscene's 1..8).
