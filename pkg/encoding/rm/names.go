package rm

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/itsfabioroma/remarkable-cli/pkg/model"
)

// ToolNames are xochitl's own tool names (magic_enum table, fw 3.29)
var ToolNames = map[model.PenType]string{
	0: "Paintbrush", 1: "Pencil", 2: "Ballpoint", 3: "Marker", 4: "Fineliner",
	5: "Highlighter", 6: "Eraser", 7: "SharpPencil", 8: "EraseSection",
	12: "Paintbrushv2", 13: "SharpPencilv2", 14: "Pencilv2", 15: "Ballpointv2",
	16: "Markerv2", 17: "Finelinerv2", 18: "Highlighterv2", 19: "SolidPen",
	21: "Calligraphy", 22: "MaskedEraser", 23: "ShadingMarker",
}

// ColorNames are xochitl's colour names
var ColorNames = map[model.PenColor]string{
	0: "Black", 1: "Gray", 2: "White", 3: "HighlighterYellow", 4: "HighlighterGreen",
	5: "HighlighterPink", 6: "Blue", 7: "Red", 8: "HighlighterStackedGray", 9: "ArgbCode",
	10: "Green", 11: "Cyan", 12: "Magenta", 13: "Yellow", 14: "HighlighterBlue",
	15: "HighlighterOrange", 16: "HighlighterGray",
}

// toolAliases maps user-facing names to the ids the current toolbar writes
var toolAliases = map[string]model.PenType{
	"ballpoint": 15, "pen": 15, "fineliner": 17, "marker": 16, "pencil": 14,
	"mechanical-pencil": 13, "mechanical": 13, "sharp-pencil": 13,
	"paintbrush": 12, "brush": 12, "calligraphy": 21, "highlighter": 18, "shader": 23,
}

// ParseTool accepts a tool alias, xochitl name or numeric id
func ParseTool(s string) (model.PenType, error) {
	k := strings.ToLower(strings.TrimSpace(s))
	if t, ok := toolAliases[k]; ok {
		return t, nil
	}
	for t, n := range ToolNames {
		if strings.ToLower(n) == k {
			return t, nil
		}
	}
	if n, err := strconv.Atoi(k); err == nil {
		return model.PenType(n), nil
	}
	return 0, fmt.Errorf("unknown tool %q", s)
}

var colorAliases = map[string]model.PenColor{
	"black": 0, "gray": 1, "grey": 1, "white": 2, "blue": 6, "red": 7,
	"green": 10, "cyan": 11, "magenta": 12, "yellow": 13,
	"highlighter-yellow": 3, "highlighter-green": 4, "highlighter-pink": 5,
	"highlighter-blue": 14, "highlighter-orange": 15, "highlighter-gray": 16,
}

// ParseColor accepts a colour alias, xochitl name, numeric id or #RRGGBB /
// #AARRGGBB. Hex colours return ColorArgb plus the ARGB value.
func ParseColor(s string) (model.PenColor, uint32, error) {
	k := strings.ToLower(strings.TrimSpace(s))
	if k == "" {
		return model.ColorBlack, 0, nil
	}
	if strings.HasPrefix(k, "#") {
		h := k[1:]
		if len(h) == 6 {
			h = "ff" + h
		}
		v, err := strconv.ParseUint(h, 16, 32)
		if err != nil || len(h) != 8 {
			return 0, 0, fmt.Errorf("bad hex colour %q", s)
		}
		return ColorArgb, uint32(v), nil
	}
	if c, ok := colorAliases[k]; ok {
		return c, DefaultARGB[c], nil
	}
	for c, n := range ColorNames {
		if strings.ToLower(n) == k {
			return c, DefaultARGB[c], nil
		}
	}
	if n, err := strconv.Atoi(k); err == nil {
		return model.PenColor(n), DefaultARGB[model.PenColor(n)], nil
	}
	return 0, 0, fmt.Errorf("unknown colour %q", s)
}
