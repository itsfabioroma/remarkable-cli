package cmd

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/itsfabioroma/remarkable-cli/pkg/model"
)

// insertPageNative adds a page entry to a .content document the way
// xochitl does: a fractional a..z index ("idx") placing it after visible
// page afterPage (0 = at the end), and CRDT timestamps "<author>:<clock>"
// using the tablet's index in cPages.uuids and the next Lamport clock.
func insertPageNative(sshT sshWriter, docID string, rawContent []byte, newPageID, template string, afterPage int) error {
	var raw map[string]any
	if err := json.Unmarshal(rawContent, &raw); err != nil {
		return fmt.Errorf("bad .content: %w", err)
	}
	if template == "" {
		template = "Blank"
	}
	cPages, _ := raw["cPages"].(map[string]any)
	if cPages == nil {
		cPages = map[string]any{}
		raw["cPages"] = cPages
	}
	pages, _ := cPages["pages"].([]any)

	// author index for this tablet in the document's uuid map
	authorIdx := 1
	if u, err := resolveAuthor(sshT, ""); err == nil {
		authorIdx = contentAuthorIndex(cPages, u.String())
	}

	// Lamport clock: one past every timestamp in the document
	clock := maxContentClock(raw) + 1
	ts := fmt.Sprintf("%d:%d", authorIdx, clock)

	// visible pages sorted by idx
	var visible []string
	var all []string
	for _, p := range pages {
		pm, _ := p.(map[string]any)
		idx := lwwString(pm["idx"])
		all = append(all, idx)
		if del, ok := pm["deleted"].(map[string]any); ok {
			if v, _ := del["value"].(float64); v != 0 {
				continue
			}
		}
		visible = append(visible, idx)
	}
	sort.Strings(visible)

	var key string
	if afterPage <= 0 || afterPage >= len(visible) {
		key = model.IndexAfter(all)
	} else {
		key = model.IndexBetween(visible[afterPage-1], visible[afterPage])
	}

	newPage := map[string]any{
		"id":       newPageID,
		"idx":      map[string]any{"timestamp": ts, "value": key},
		"template": map[string]any{"timestamp": ts, "value": template},
		"modifed":  strconv.FormatInt(time.Now().UnixMilli(), 10),
	}
	cPages["pages"] = append(pages, newPage)

	if pc, ok := raw["pageCount"].(float64); ok {
		raw["pageCount"] = pc + 1
	} else {
		raw["pageCount"] = len(visible) + 1
	}

	out, _ := json.MarshalIndent(raw, "", "    ")
	contentPath := filepath.Join("/home/root/.local/share/remarkable/xochitl", docID+".content")
	return sshT.WriteRawFile(contentPath, out)
}

func lwwString(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["value"].(string)
	return s
}

// contentAuthorIndex finds (or registers) uuid in cPages.uuids
func contentAuthorIndex(cPages map[string]any, u string) int {
	list, _ := cPages["uuids"].([]any)
	maxIdx := 0
	for _, e := range list {
		em, _ := e.(map[string]any)
		n, _ := em["second"].(float64)
		if strings.EqualFold(fmt.Sprint(em["first"]), u) {
			return int(n)
		}
		maxIdx = max(maxIdx, int(n))
	}
	cPages["uuids"] = append(list, map[string]any{"first": u, "second": maxIdx + 1})
	return maxIdx + 1
}

// maxContentClock scans every "a:b" timestamp in the document
func maxContentClock(v any) int {
	best := 0
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if k == "timestamp" {
				if s, ok := e.(string); ok {
					if _, c, ok := strings.Cut(s, ":"); ok {
						if n, err := strconv.Atoi(c); err == nil {
							best = max(best, n)
						}
					}
				}
				continue
			}
			best = max(best, maxContentClock(e))
		}
	case []any:
		for _, e := range x {
			best = max(best, maxContentClock(e))
		}
	}
	return best
}
