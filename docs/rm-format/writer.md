# xochitl v6 `.rm` SERIALIZER (writer) — reverse-engineered spec

Target: `/usr/bin/xochitl` fw 3.29.0.153, sha256 `9d6d844d…42dd4`, aarch64 PIE, stripped.
Addresses below are **Ghidra** addresses (= objdump vaddr + 0x100000).
Tags: **[O]** observed in binary (decompiled writer), **[C]** corroborated on corpus
(106 real files, 18,794 blocks), **[I]** inferred.

**Headline [C]:** a Python re-encoder implementing exactly this spec (`scratchpad/tools/rt.py`,
`rt7.py`) re-serializes **every block of all 106 corpus files byte-identically**
(9,0,10,13,1,2,3,4,5,8 = 18,786 blocks + all 8 RootText blocks, 0 failures).

## Key functions

| Ghidra addr | role |
|---|---|
| `0xa0aac0` | `writeSceneFileV6` (linesfile.cpp): writes header, calls block writer, fsync, tmp→rename w/ `.backup` |
| `0xd07f10` | binary scene writer: emits all blocks in order |
| `0xd05f20` | JSON debug dump of same scene (env `SCENE_FILE_V6_DEBUG` → `<file>.json`) |
| `0xd1d380`/`0xd00780` | build/emit 8-byte block header |
| `0xd0eb70` | write varuint (LEB128, used for tags & small ints) |
| `0xd10140` / `0xcfef50` / `0xd14800` | write u8 / u32 LE / raw bytes |
| `0xd104d0` | write CrdtId |
| `0xd14970` | write CRDT item envelope (tags 2..6 + extra) |
| `0xd33090` | write item value (type byte + per-type body) |
| `0xd56e50` line, `0xd21b80` glyph, `0xd2b230` image, (inline) group | value bodies |
| `0xd14d00` SceneInfo, `0xd1a470` SceneImagesTable, `0xd99570` RootText | block bodies |
| `0xcfe610` | value-type → block-type map |

## 1. File header [O][C]

`writeSceneFileV6` does `QIODevice::write("reMarkable .lines file, version=6          ", 0x2b)`:
exactly **43 bytes** = `reMarkable .lines file, version=6` + **10 ASCII spaces** (0x20), no NUL.
If write ≠ 43 → "Failed to write header". Then `FUN_00d07f10(dev, scene, 0x100000, 0x6400000)`:
per-block payload buffer = **1 MiB** (overflow → write error), RootText may grow up to **100 MiB**.
Writer also refuses > 0x724924 (7,489,828) total points per file; each line is truncated to
**30,000 points** on write [O]. Commit: write temp, fsync, rename old→`.backup`, rename temp→final, remove backup [O].

## 2. Block envelope and ORDER

### Envelope (8 bytes) [O][C]
`FUN_00d1d380(hdr, type, cur, min, unk, len)` packs `type<<56 | cur<<48 | min<<40 | unk<<32 | len`;
`FUN_00d00780` writes it as **u64 LE**, i.e. bytes:

```
u32 payload_len (LE) | u8 unk (=0 always) | u8 min_version | u8 cur_version | u8 block_type
```
(payload follows; corpus: unk=0 in 18,786/18,786 blocks.)

### Order emitted by `FUN_00d07f10` [O][C]
1. **9 Uuid2Index** (author table) — (min 1, cur 1)
2. **0 MigrationInfo** — (1,1)
3. **10 PageStats** — (min 0, cur 1)
4. **13 SceneInfo** — (min 0, cur 1)
5. **14 SceneImagesTable** — (3,3), *only if the scene has images*
6. **1 SceneTreeMove** × N (all tree moves, scene+0x200 vector) — version preserved from file, default (1,1)
7. **7 RootText** — only if present; version preserved, default (1,1)
8. **2 SceneTreeNode** × N (all nodes) — version preserved from file, default **cur 2 / min 1**
9. For each tree node (same order as step 8), its CRDT-sequence items in sequence order:
   **3/4/5/8/15** blocks (interleaved as they appear in the sequence).
10. **Unknown blocks** read from the file (reader stashes them, scene+0x330) are re-emitted **verbatim at the end**.

Corpus run-length orders (top): `9,0,10,13,1,2,4,5` (42 files), `…,4,5,8,5` (12), `9,0,10,13,1,7,2,4,5,4,5` (2, with RootText) — all consistent [C].

### Version bytes per item block (from value vtable getters, preserved if read from file) [O][C]
| block | value type byte | default (min,cur) | corpus |
|---|---|---|---|
| 3 CrdtGlyphItem | 1 | (1,1) | (1,1) ×137 |
| 4 CrdtGroupItem | 2 | (1,1) | (1,1) ×398 |
| 5 CrdtLineItem | 3 | (2,2) | (2,2) ×16,648 |
| 8 CrdtTombstoneItem | none (or type 6) | (1,1) | (1,1) ×117 |
| 15 CrdtImageItem | 7 | (2,2) | — |
Value-type→block map `FUN_00cfe610`: 6→8, 7→15, 2→4, 3→5, else→3. Value types 4,5 and 0 → "Attempt to write an item of unknown type" (save aborts).

## 3. Primitive encodings [O][C]

- **varuint**: LEB128 (7 bits/byte, MSB=continuation). Writer `0xd0eb70` takes 16-bit input (tags, author ids).
- **tag**: `varuint((index<<4) | wire_type)`; wire types 1=u8, 4=u32/f32 (4 B), 8=f64 (8 B), 0xC=sub-block, 0xF=CrdtId. Tags ≥ 8 need 2 bytes (e.g. `8f 01` = (8,ID), `91 01` = (9,u8), `a4 01` = (10,u32), `9c 01` = (9,sub)).
- **sub-block**: tag `(i,0xC)`, **u32 LE length** placeholder, body, then length patched. Writer frequently writes a tag+len and *rewinds* it if the body is empty (so empty optional subs vanish).
- **CrdtId**: `varuint(author_index)` + `varuint(counter)`; in memory id = `author<<48 | counter(48 bits)`. Author written through a remap table (in-memory author → file index of the Uuid2Index table); reader caps counter at 48 bits (larger → id 0). For author < 128 this is 1 byte (matches the common "u8 + varuint" description). Zero id = `00 00`.
- **string** (always inside a sub-block): `varuint byte_len`, `u8 is_ascii` — **writer always writes 1** —, UTF-8 bytes. [C: 503/503 labels have 1]
- **LWW<T>** register: sub-block `{ (1,0xF) timestamp CrdtId, (2,…) value, [extra] }`. Value encodings used: bool/u8 → `(2,1) u8`; id → `(2,0xF)`; f32 → `(2,4)`; string → `(2,0xC){string}`; others → `(2,0xC){raw}`.
- **extra bytes**: nearly every structure keeps the unparsed tail bytes it read (`FUN_00d0e120`) and the writer **appends them back** at the same level (block tail, sub-block tail, value tail). Unknown whole blocks are kept and re-emitted at file end. ⇒ forward-compatible round-trip.

## 4. Per-block field layout (writer order)

Notation `t(i,T)`. "always" = unconditionally written by the writer.

### 9 Uuid2Index ("authors") [O][C]
```
varuint count
count × t(0,C){ varuint uuid_len(=16) ; 16 B uuid ; u16 LE author_index }
```
(no block tail written). UUID bytes as stored (rmscene's LE-first-3-fields interpretation applies).

### 0 MigrationInfo (JSON keys: migrationId, device) [O][C]
`t(1,F) migrationId` · `t(2,1) device(bool)` · `t(3,1) u8 (unnamed)` · extra. All three always.

### 10 PageStats (loads, merges, textChars, textLines, keyboardCount) [O][C]
`t(1,4) loads` · `t(2,4) merges` · `t(3,4) textChars` · `t(4,4) textLines` · `t(5,4) keyboardCount` · extra.
Note: writer emits **loads = stored+1** (load counter bumps on every save) [O]. Reader keeps only the first PageStats block.

### 13 SceneInfo [O][C] (JSON keys in brackets)
```
t(1,C) LWW<CrdtId>  [currentLayer]         {ts, t(2,F) layer id}
t(2,C) LWW<bool>    [backgroundVisible]
t(3,C) LWW<bool>    [rootDocumentVisible]
   (tag 4 [maxWidth] is never written)
t(5,C) {i32 w, i32 h} [paperSize]           (int-cast of the double size; corpus 1404,1872)
t(6,C) LWW{ts, t(2,C){32 B = 4×f64}} [extendedContentRect]   (corpus: zeros)
t(7,C) {f64 w, f64 h} [paperSizeF]
t(8,C) LWW{ts, t(2,C){f64 w, f64 h}} [lwwPaperSizeF]
t(9,C) LWW{ts, t(2,C){varuint}} [preferredLayout]  (corpus value 2)
extra
```
All 8 are always written by this firmware; 17/106 corpus files lack tag 9 (older firmware, never re-saved) [C].

### 1 SceneTreeMove (id, node, item, update) [O][C]
`t(1,F) tree id` · `t(2,F) node id` · `t(3,1) bool` · `t(4,C){ t(1,F) parent id ; sub-extra }` · extra.

### 2 SceneTreeNode (id, name, node, obs1-3, anchorId, anchorMode, anchorThreshold, AnchorInitialOriginX) [O][C]
```
t(1,F)  node id
t(2,C)  LWW<string> name/label
t(3,C)  LWW<bool>   visible   ("node")
  -- tags 4,5,6 are legacy (read-only: obs1..3); writer never emits them
if anchorId.timestamp != 0:            (288/503 corpus nodes)
  t(7,C)  LWW<CrdtId> anchorId
  t(8,C)  LWW<u8>     anchorMode
  t(9,C)  LWW<f32>    anchorThreshold
  t(10,C) LWW<f32>    AnchorInitialOriginX
extra
```
Header version: cur = stored (default 2), min = stored (default 1).

### CRDT item blocks 3/4/5/8/15 — envelope (`FUN_00d14970`) [O][C]
```
t(1,F) parentId (tree node id)       -- written by caller before the envelope
t(2,F) item id
t(3,F) left id
t(4,F) right id
t(5,4) deletedLength (u32)
if deletedLength == 0 and value != null:
   t(6,C){ u8 value_type ; value body }   (sub omitted if body empty)
extra
```
Corpus: 1,985 items without value all have deletedLength>0; no item has both [C].
Tombstone = item with null value + deletedLength>0 → block 8 (1,1).

### Value: group (type 2) [O][C]
`t(2,F) nodeId` · extra.

### Value: CrdtLineItem (type 3) (keys: tool, color, thicknessScale, startingLength, points, ts, moveId, argbCode, sourceId) [O][C]
```
t(1,4) u32 tool
t(2,4) u32 color
t(3,8) f64 thicknessScale
t(4,4) f32 startingLength
t(5,C) points: count*14 bytes, count = min(npoints, 30000)
t(6,F) ts (CrdtId)                         always
t(7,F) moveId        only if nonzero       (corpus 2,302 lines)
t(8,4) u32 argbCode  only if color == 9    (corpus: 10 lines, all color 9; no color-9 line without it)
t(9,F) sourceId      only if nonzero       (NEW in fw 3.x; 0 in corpus)
extra
```
Point record, always **14 bytes** on write (v2 format; corpus 14,803/14,803 point blobs are multiples of 14):
`f32 x, f32 y, u16 speed, u16 width, u8 direction, u8 pressure` (layout confirmed by line equality fn `0xd51390`).
No v1 (6×f32) points are ever written by this firmware. Defaults for a fresh line (factory `0xcfe650`):
color 9, argb 0xff000000, thicknessScale 1.0. `moveId` is cleared when a line is cloned (copy/paste).

### Value: CrdtGlyphItem (type 1) (keys: start, length, color, text, rects, first, last, includeLastId, colorCode) [O][C]
```
if first == 0:  t(2,4) u32 start ; t(3,4) u32 length       (124/125 corpus)
t(4,4) u32 color
t(5,C){ string text }
t(6,C){ varuint n ; n × (f64 x, f64 y, f64 w, f64 h) }
if first != 0:  t(7,F) first ; t(8,F) last ; t(9,1) u8 includeLastId   (1/125 corpus)
t(10,4) u32 colorCode (ARGB)   always (125/125)
extra
```

### Value: CrdtImageItem (type 7) (keys: imageRef, boundsTimestamp, vertices, indices, moveId) [O] (no corpus sample)
```
t(1,C) imageRef: { t(1,F) ts ; t(2,C){ 16 B uuid } }        LWW<QUuid>
t(2,F) boundsTimestamp
t(3,C) vertices: { varuint n_floats ; n × f32 }   = 4 vertices × (x, y, u, v)
t(4,C) indices:  { varuint n ; n × u32 }          = [0,1,2, 2,3,0]
t(5,F) moveId   only if nonzero
extra
```
Vertices come from the image rect (x,y,w,h) mapped through the item's QTransform; corner order
(x,y,0,0),(x+w,y,1,0),(x+w,y+h,1,1),(x,y+h,0,1) [O for construction in `0xd26520`; I for exact uv order].
UUID 16 bytes = QUuid as 128-bit integer written little-endian, i.e. **RFC-4122 byte string reversed** [I from byteswap code].

### 14 SceneImagesTable (3,3) [O] (no corpus sample)
```
t(1,C){ varuint count ;
  count × t(0,C){ 16 B uuid (same reversed encoding)
                  t(1,C) LWW<string>  {ts, t(2,C){string}}  (image name/path)
                  t(2,C) LWW<rect>    {ts, t(2,C){ t(1,1) hasRect ; if hasRect: t(2,4) x ; t(3,4) y ; t(4,4) w ; t(5,4) h }}
                  entry-extra } }
block-extra
```
(empty table → `t(1,C){00}`). w/h written as right-left+1 / bottom-top+1 (QRect).

### 7 RootText (keys: parentId, text, position, textWidthLegacy, settings) [O][C 8/8 byte-exact]
```
t(1,F) block id
t(2,C){
   t(1,C){ t(1,C){ varuint n ;
       n × t(0,C){ t(2,F) id ; t(3,F) left ; t(4,F) right ; t(5,4) deletedLength ;
                   if deletedLength==0: t(6,C){ string ; [t(2,4) u32 format if ≠0] } ; extra } } }
   t(2,C){ t(1,C){ varuint n ;
       n × ( CrdtId charId (untagged) ; t(1,F) ts ;
             t(2,C){ t(1,1) style_legacy ; [t(2,1) base_style ; t(3,4) style_properties] ; extra } ) } }
   extra }
t(3,C){ f64 x ; f64 y }                position
t(4,4) f32 width                       textWidthLegacy
t(5,C){ t(1,C){ t(1,F) ts ; t(2,4) f32 textWidth } }   settings
extra
```

## 5. What a native-looking new stroke needs (writer-side facts)
- Block 5 header bytes `len,00,02,02,05`; envelope with parent = layer node id (e.g. `0:11`), unique item id
  (author = this device's index in block 9, counter > all used counters), left/right = neighbours in the
  layer's CRDT sequence (`0:0` = sequence ends), deletedLength 0.
- Value type 3, tags 1-6 always; omit 7/9 unless set; tag 8 only with color 9.
- 14-byte points, ≤ 30,000 per line.
- Block order matters only as above; the reader integrates items by parent/left/right ids [I].

## Open / not verified
- Semantics of `sourceId` (line tag 9), MigrationInfo tag 3, SceneTreeMove "daria" (5th JSON key, never written).
- Exact uv/corner order and the "reversed RFC" UUID byte order for image items: inferred from decompiled
  bit-twiddling, no corpus sample.
- Point-format selection on *read* for version-1 line blocks was not part of this (writer) task.

## 6. Local author UUID, CrdtId allocation, Left/Right of a new stroke (coordinator follow-up)

### Author UUID = UUIDv5(X.500 namespace, deviceId) — [O] + [C exact match]
- `FUN_008cb170` (library-metadata.cpp, `setDeviceId` → `setAuthorId`): lazily
  `QUuid::fromString("6ba7b814-9dad-11d1-80b4-00c04fd430c8")` (= RFC-4122 **NameSpace_X500**), then
  `QUuid::createUuidV5(ns, deviceId.toUtf8())`. Log strings: "Library requires a non-empty deviceId",
  "Setting authorId for deviceId", "Failed to create UUID for authorId: id={}, ns={}, result={}".
  (Other createUuidV5 caller `0x6e3230` is calendar/`seriesId`, unrelated.)
- deviceId = the device **serial**, the same value as the `device-id` claim of the cloud `devicetoken`
  JWT in `/home/root/.config/remarkable/xochitl.conf` (`devicetoken=`). For this tablet:
  `uuid5(NAMESPACE_X500, "<SERIAL>")` = **d28f74d6-2b6c-53b0-88ca-733edf294fa5** — exact match
  with the author seen in the files [C]. (Not machine-id/soc serial `331e8a09dabe36c5`, not the CLI's cloud deviceId.)
- Uuid2Index stores it in RFC byte order (`d2 8f 74 d6 2b 6c …`), as the coordinator noted [C].
  The u16 after the UUID is that author's file-local index used in every CrdtId's first varuint
  (e.g. this device is index 1 or 2 depending on the page).

### New-item CrdtId allocation — [C] strong, mechanism [I]
- New items get `(local_author_index, counter)` with counters monotonically increasing in creation order;
  gaps appear where other ops (tombstones/erases, LWW timestamps, node creation) consumed ids.
- Across authors it behaves like a **Lamport clock**: when the author changes along a layer sequence,
  the new author's counter is above the running max of all counters in 30/37 switches (15 multi-author
  pages); the 7 exceptions are consistent with concurrent/mid-sequence inserts. ⇒ safe rule for writing
  natively: `counter = max(counter of every CrdtId in the page, any author, any role) + 1`, then +1 per item.
  (The allocator function itself was not located; stripped binary — inferred.)
- Line value tag 6 `ts` is NOT the item clock: 14,483/14,803 lines have `ts = 0:1`.

### Left/Right of a freshly drawn stroke — [C]
- For this device's author (d28f…): 9,128 of 10,468 line/glyph items have
  **left = id of the item immediately preceding it in the layer's sequence (the previous last item), right = 0:0**
  (append at end). Other observed shapes: L=0:0,R=0:0 (719; e.g. whole Main pages after compaction/merge),
  L=other,R=nonzero (insert between, from undo/reinsert/merge).
- So a native stroke appended to layer `0:11`: `parent=0:11, id=(me, next), left=<last item id in that
  layer (incl. tombstones)>, right=0:0, deletedLength=0`, emitted as the last block of that layer's items.
