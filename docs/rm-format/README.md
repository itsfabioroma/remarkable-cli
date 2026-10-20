# reMarkable v6 `.rm` format (xochitl 3.29)

Reverse engineered from the shipped `xochitl` binary (Ghidra via REA) and checked against real device files.

- [blocks.md](blocks.md) – every block's read layout (SceneInfo, RootText, glyphs, images, tree, authors)
- [writer.md](writer.md) – serializer: block order, versions, optional-field rules, author uuid, id allocation
- [pen.md](pen.md) – pen input → stored points: tool/colour enums, per-tool width/pressure builders, shapes

Implementation: `pkg/encoding/rm` (`Decode`/`Encode`, `NewPage`, `Editor`, `Pen`).
