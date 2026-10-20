---
name: remarkable-cli
description: Interact with a reMarkable Paper Pro tablet. Use this skill whenever the user mentions their reMarkable, wants to manage tablet documents (list, upload, download, delete, move), export handwritten notes, write text onto notebook pages, manage pages and tags, change splash screens, manage SSH access, or monitor the tablet for changes. Also use when the user says "remarkable", "tablet", "e-ink", "paper pro", "my notes on the device", "write on the tablet", or references syncing handwritten content.
---

# remarkable-cli

Go CLI for reMarkable Paper Pro. One binary, two transports (SSH + Cloud), JSON output by default.

Install: `go install github.com/itsfabioroma/remarkable-cli@latest` or `remarkable` if already built.

## First-time setup

```bash
remarkable connect                                     # interactive wizard (cloud + optional SSH)
remarkable connect --cloud-only                        # cloud only, no SSH
remarkable connect 192.168.1.5 --password "pass"       # SSH setup with saved password
remarkable connect 192.168.1.5 --ssh-only              # add SSH to existing cloud config
```

`connect` is an interactive wizard: cloud auth first (works for everyone), then optional SSH for write access (requires developer mode). Saves everything including password. Cloud is the primary transport (~3s), SSH is the power-user fallback (~1s, full access).

## Commands

### Documents
```bash
remarkable ls                          # list docs (JSON, trash filtered)
remarkable ls --all                    # include trashed docs
remarkable ls --tag "work"             # filter by tag
remarkable get "Document Name"         # download PDF/EPUB
remarkable put report.pdf "Folder"     # upload
remarkable rm "Old Draft"              # delete
remarkable mv "Draft" "Final"          # rename
remarkable mv "Doc" "Folder"           # move into folder
remarkable mkdir "Projects"            # create folder
```

### Write text onto pages
```bash
remarkable write "Notebook" --text "Hello from the agent" --new-page
remarkable write "Notebook" --text "Appended below existing content" --page 2
remarkable write "Notebook" --text "Long text auto-wraps and scales to fit"
```
Text appears as pen strokes (Fineliner). Auto-scales based on length — short text is large, long text wraps. When writing to an existing page, appends below existing content. Requires SSH.

### Export and read handwritten pages
```bash
remarkable export "Notebook"                   # all pages → PNG
remarkable export "Notebook" --page 19         # single page → PNG
remarkable export "Notebook" --page 19 --svg   # SVG instead
remarkable export "Notebook" -o /tmp/notes     # custom output dir
```
Default output is PNG (readable by AI agents). Falls back to cloud when SSH unavailable. To read a page: export it, then read the PNG file.

**Agent workflow to read handwriting:**
```bash
remarkable export "Main" --page 19 -o /tmp/notes
# then read /tmp/notes/page_019.png with your vision capability
```

### Page management
```bash
remarkable pages "Notebook"                                     # list pages
remarkable pages add "Notebook"                                 # add blank page at end
remarkable pages add "Notebook" --template "P Grid medium"      # with template
remarkable pages add "Notebook" --after 3                       # insert after page 3
remarkable pages rm "Notebook" --page 5                         # delete page
remarkable pages move "Notebook" --page 5 --to 2                # reorder within notebook
remarkable pages copy "Source NB" --page 3 --to "Dest NB"       # copy to another notebook
remarkable pages move-to "Source NB" --page 3 --to "Dest NB"    # move to another notebook
```
Requires SSH.

### Tag management
```bash
remarkable tag "Notebook" "work"                     # add doc tag
remarkable tag "Notebook" "work" --rm                # remove tag
remarkable tag "Notebook" "important" --page 3       # tag a page
remarkable tags                                      # list all tags
```
Requires SSH.

### Splash screens
```bash
remarkable splash list                    # show current screens
remarkable splash set image.png           # replace sleep screen (auto-resize)
remarkable splash set image.jpg poweroff  # replace specific screen
remarkable splash restore                 # restore original
```
Screens: sleep, poweroff, starting, battery, reboot. Auto-resizes to 1620x2160. Requires SSH.

### Dark mode (white on black)
```bash
remarkable darkmode on                     # temporary system-wide dark display, including menus
remarkable darkmode off                    # restore normal rendering
remarkable darkmode status                 # supported/enabled/active plus firmware identity
```
Requires SSH and the supported Paper Pro 3.29.0.153 build (exact xochitl hash
checked). On/off restart the UI. Reboot clears the setting; any later UI process
restart falls back to normal rendering, and `darkmode on` re-enables it.
While installed, tap the top-right battery indicator for quick settings and its **Dark mode** switch
for changing between dark and white without restarting the UI. `status`
reports the running helper as `active` and the selected appearance as `dark`.
CLI `off` removes the helper and its menu switch.
Transforms the display without changing documents or stored pen colors.
Use normal Blank/light templates and the black pen (shown white on screen).
Already dark documents appear light while enabled. White new pages with dark
toolbars can mean the last-used template is the earlier custom Dark Blank;
select normal Blank instead. Do not claim success from
`enabled` alone: `active` verifies that the current UI process has run the display transform.

For document copies that remain dark independently of the display setting:

```bash
remarkable new "Night notes" --dark             # notebook of black pages (PDF), write with white/colour pens
remarkable new "Night notes" --dark --pages 200 # page count (default 100)
remarkable put paper.pdf --dark                 # upload an inverted copy
remarkable put book.epub --dark                 # EPUB: dark stylesheet, still reflowable
remarkable dark "Deep Work"                     # dark copy of a doc already on the device → "Deep Work (dark)"
```
PDFs keep vector text, so highlighting and search still work, but images come out as negatives. `new --dark` uses a PDF because the tablet only lets Connect subscribers apply custom templates. `new --dark` requires SSH; `dark` and `put --dark` work on either transport.

### Read document text
```bash
remarkable read "Document Name"              # full text from PDF/EPUB
remarkable read "Document Name" --page 5     # single page
```
Extracts text from PDFs (via pdftotext) and EPUBs (built-in). Returns searchable text. Works over SSH and cloud.

### Extract highlights
```bash
remarkable highlights "Document Name"           # all highlights as JSON
remarkable highlights "Document Name" --page 5  # single page
remarkable highlights "Document Name" --markdown # as markdown blockquotes
```
Parses .highlights/ folder, merges adjacent highlights (3-char gap tolerance). Requires SSH.

### Backup
```bash
remarkable backup                   # structured backup to ./remarkable-backup/
remarkable backup /path/to/dir      # custom destination
remarkable backup --raw             # raw xochitl tar.gz
```
Downloads all documents preserving folder structure. Renders notebook pages as PNG. Requires SSH.

### Search
```bash
remarkable search "meeting"          # fuzzy name search
remarkable search "PMF" --tag work   # filter by tag
```
Case-insensitive substring search across document names. Works over SSH and cloud.

### Fetch URL
```bash
remarkable fetch https://example.com/paper.pdf
remarkable fetch https://arxiv.org/pdf/2401.12345.pdf "Papers"
```
Downloads a PDF from a URL and uploads to the device in one command. Direct PDF URLs only.

### Document info
```bash
remarkable info "Document Name"
```
Shows: name, path, type, pages, tags, last modified, ID. Quick lookup for agents.

### Refresh (reload device UI)
```bash
remarkable refresh                        # restart xochitl so changes appear
```
Call after put, mkdir, rm, mv, or fetch — especially after bulk operations. Without refresh, uploaded docs won't be visible on the device screen until the next manual reboot.

### Device management
```bash
remarkable password "newpass"             # change SSH password
remarkable setup-key                      # install SSH key (passwordless)
remarkable watch --on-change "cmd {id}"   # monitor for changes
remarkable auth                           # cloud authentication
remarkable disconnect                     # forget device
```

## Transport rules

| Transport | Speed | Capabilities |
|-----------|-------|-------------|
| Cloud | ~3s | Read: ls, get, export, read, search |
| SSH | ~1s | Everything (requires developer mode) |

Cloud is the default transport. SSH is optional for write operations: put, rm, mv, mkdir, write, pages, tag, watch, splash, password, setup-key, highlights, backup, fetch, refresh.

All commands auto-detect the best transport. Cloud is tried first, SSH is the fallback.

## Output format

JSON by default when stdout is not a terminal. Errors are structured:
```json
{"error": "description with actionable hints", "code": "transport_unavailable"}
```

Error codes: `transport_unavailable`, `not_found`, `permission_denied`, `auth_required`, `auth_expired`, `unsupported_operation`, `corrupted_data`, `conflict`

Every error includes hints about what to run next. The agent reads the error and follows the hint.

## Typical agent workflows

### Read and process notes
```bash
remarkable connect 192.168.1.5
remarkable ls
remarkable export "My Notes" -o /tmp/notes
# read SVG files in /tmp/notes/
```

### Write agent output to tablet
```bash
remarkable write "Daily Notes" --text "Summary: discussed Q2 targets, action items below" --new-page
remarkable write "Daily Notes" --text "1. Follow up with team\n2. Review budget" 
```

### Organize notebooks
```bash
remarkable pages add "Work" --template "P Grid medium"
remarkable pages move "Work" --page 5 --to 1
remarkable tag "Work" "priority"
```

### Monitor and react
```bash
remarkable watch --on-change "process_notes.sh {id}"
```
