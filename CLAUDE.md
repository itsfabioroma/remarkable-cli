# remarkable-cli

Go CLI for reMarkable Paper Pro. SSH + Cloud transports, JSON output for agents.

## Build & test

```bash
go build -o remarkable .
go test ./...
```

## Architecture

```
cmd/           cobra commands (ls, get, put, rm, mv, mkdir, export, watch, splash, read, highlights, backup, search, fetch, info, etc)
pkg/transport/ SSH + Cloud transports, auto-detect
pkg/extract/   EPUB text extraction, highlight parsing
pkg/model/     Document, Metadata, Tree, Pen types, Error envelope
pkg/encoding/  v6 .rm codec: full typed decode/encode (scene.go), CRDT editor (edit.go), native pen synthesis (pen.go); spec in docs/rm-format/
pkg/render/    SVG renderer
pkg/dark/      dark mode: PDF inversion (Difference-blend overlay, stays vector), EPUB dark CSS, black-page PDF notebooks
pkg/darkmode/  temporary system-wide display transform; firmware-guarded native shim, SSH on/off/status
pkg/auth/      Cloud auth (device registration, token management)
```

One transport interface. SSH is primary (fast, full access). Cloud is read-only fallback.

## Testing

```bash
go test ./...
```

Real .rm fixtures from a Paper Pro in `testdata/fixtures/`.

## Skill routing

When the user's request matches an available skill, ALWAYS invoke it using the Skill
tool as your FIRST action. Do NOT answer directly, do NOT use other tools first.
The skill has specialized workflows that produce better results than ad-hoc answers.

Key routing rules:
- Product ideas, "is this worth building", brainstorming → invoke office-hours
- Bugs, errors, "why is this broken", 500 errors → invoke investigate
- Ship, deploy, push, create PR ��� invoke ship
- QA, test the site, find bugs → invoke qa
- Code review, check my diff → invoke review
- Update docs after shipping → invoke document-release
- Weekly retro → invoke retro
- Design system, brand → invoke design-consultation
- Visual audit, design polish → invoke design-review
- Architecture review → invoke plan-eng-review
- Save progress, checkpoint, resume → invoke checkpoint
- Code quality, health check → invoke health
