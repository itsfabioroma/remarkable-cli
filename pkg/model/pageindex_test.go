package model

import "testing"

func TestIndexBetween(t *testing.T) {
	cases := [][2]string{{"", ""}, {"ba", "bb"}, {"ba", ""}, {"zz", ""}, {"bw", "zoaa"}, {"zoab", "zoac"}, {"a", "b"}, {"bu", "buc"}, {"zoaa", "zz"}}
	for _, c := range cases {
		k := IndexBetween(c[0], c[1])
		if !ValidIndex(k) || !(k > c[0]) || (c[1] != "" && !(k < c[1])) {
			t.Errorf("between(%q,%q) = %q", c[0], c[1], k)
		}
	}
	if k := IndexAfter([]string{"ba", "zz", "zoac"}); !(k > "zz") || !ValidIndex(k) {
		t.Errorf("after = %q", k)
	}
}
