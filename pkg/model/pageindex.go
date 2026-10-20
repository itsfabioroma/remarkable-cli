package model

// pageindex.go: xochitl orders notebook pages by a fractional index string
// over the alphabet a..z (e.g. "ba", "bb", "zoaa", "zz"); anything else is
// rejected as "Page ... has invalid index" (pagemap.cpp).

const (
	idxMin = 'a'
	idxMax = 'z'
)

// IndexBetween returns a key strictly between a and b ("" = open end)
func IndexBetween(a, b string) string {
	var out []byte
	for i := 0; ; i++ {
		ca := byte(idxMin) // a padded with 'a'
		if i < len(a) {
			ca = a[i]
		}
		cb := byte(idxMax + 1) // open upper end
		if b != "" {
			cb = idxMin
			if i < len(b) {
				cb = b[i]
			}
		}
		if b != "" && i >= len(b) {
			// b exhausted: a < b impossible below; extend after a
			cb = idxMax + 1
		}
		if cb-ca > 1 {
			out = append(out, ca+(cb-ca)/2)
			return string(out)
		}
		out = append(out, ca)
		if cb-ca == 1 {
			// no room here: continue after a's tail with an open upper end
			b = ""
		}
	}
}

// IndexAfter returns a key sorting after every key in keys
func IndexAfter(keys []string) string {
	max := ""
	for _, k := range keys {
		if k > max {
			max = k
		}
	}
	return IndexBetween(max, "")
}

// ValidIndex reports whether s uses only the a..z alphabet
func ValidIndex(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < idxMin || s[i] > idxMax {
			return false
		}
	}
	return true
}
