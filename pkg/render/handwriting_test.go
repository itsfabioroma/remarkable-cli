package render

import (
	"reflect"
	"testing"
)

func TestHandwriteDeterministicAndWraps(t *testing.T) {
	o := HandOptions{Left: -600, Top: 200, Width: 400, Seed: 3}
	a, bottom := Handwrite("hello handwritten world, wrapping nicely", o)
	b, _ := Handwrite("hello handwritten world, wrapping nicely", o)
	if len(a) == 0 || !reflect.DeepEqual(a, b) {
		t.Fatal("handwriting must be non-empty and deterministic per seed")
	}
	if bottom < 200+2*2.1*46 {
		t.Fatalf("expected wrapping onto 3+ lines, bottom=%v", bottom)
	}
	for _, s := range a {
		for _, p := range s {
			if p.X < -600-20 || p.X > -600+400+60 {
				t.Fatalf("stroke outside wrap width: %v", p)
			}
		}
	}
}
