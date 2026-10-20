package rm

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

// corpusFiles returns repo fixtures plus any .rm under $RM_CORPUS
func corpusFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	roots := []string{filepath.Join("..", "..", "..", "testdata", "fixtures")}
	if extra := os.Getenv("RM_CORPUS"); extra != "" {
		roots = append(roots, extra)
	}
	for _, root := range roots {
		filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() && filepath.Ext(p) == ".rm" {
				files = append(files, p)
			}
			return nil
		})
	}
	if len(files) == 0 {
		t.Skip("no .rm fixtures")
	}
	return files
}

func TestDecodeEncodeRoundTrip(t *testing.T) {
	for _, path := range corpusFiles(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		f, err := DecodeStrict(data)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}

		out := f.Encode()
		if !bytes.Equal(out, data) {
			t.Errorf("%s: round-trip mismatch at byte %d (len %d vs %d)",
				path, firstDiff(out, data), len(out), len(data))
		}
	}
}

func firstDiff(a, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return min(len(a), len(b))
}

// device files store each parent's items in ascending id order, and the
// resolved sequence must honour every item's left/right neighbours
func TestSequenceOrdering(t *testing.T) {
	for _, path := range corpusFiles(t) {
		data, _ := os.ReadFile(path)
		f, err := Decode(data)
		if err != nil {
			t.Fatal(err)
		}
		byParent := map[CrdtId][]*SceneItemBlock{}
		for _, b := range f.Blocks {
			if it, ok := b.(*SceneItemBlock); ok {
				byParent[it.ParentID] = append(byParent[it.ParentID], it)
			}
		}
		for parent, fileOrder := range byParent {
			for i := 1; i < len(fileOrder); i++ {
				a, b := fileOrder[i-1].ItemID, fileOrder[i].ItemID
				if a.Part2 > b.Part2 || (a.Part2 == b.Part2 && a.Part1 > b.Part1) {
					t.Errorf("%s parent %v: file order not ascending: %v then %v", path, parent, a, b)
				}
			}

			seq := f.sequence(parent)
			if len(seq) != len(fileOrder) {
				t.Errorf("%s parent %v: seq %d items, file %d", path, parent, len(seq), len(fileOrder))
				continue
			}
			pos := map[CrdtId]int{}
			for i, it := range seq {
				for k := uint32(0); k < max(it.DeletedLength, 1); k++ {
					pos[CrdtId{it.ItemID.Part1, it.ItemID.Part2 + uint64(k)}] = i
				}
			}
			for i, it := range seq {
				if l, ok := pos[it.LeftID]; ok && !it.LeftID.Zero() && l > i {
					t.Errorf("%s: %v placed before its left %v", path, it.ItemID, it.LeftID)
				}
				if r, ok := pos[it.RightID]; ok && !it.RightID.Zero() && r < i {
					t.Errorf("%s: %v placed after its right %v", path, it.ItemID, it.RightID)
				}
			}
		}
	}
}

func TestNewPageMatchesDevice(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "fixtures", "blank", "paperpro.rm"))
	if err != nil {
		t.Fatal(err)
	}
	author := uuid.MustParse("d28f74d6-2b6c-53b0-88ca-733edf294fa5")
	got := NewPage(author, PaperPro).Encode()
	if !bytes.Equal(got, want) {
		t.Fatalf("NewPage differs from device blank page at byte %d", firstDiff(got, want))
	}
}

func TestDeviceAuthorUUID(t *testing.T) {
	got := DeviceAuthorUUID("RM02A00525800ZZ").String()
	if got != "d28f74d6-2b6c-53b0-88ca-733edf294fa5" {
		t.Fatalf("got %s", got)
	}
}

// the first stroke on a fresh device page is 1:16 (system ids end at 0:15)
func TestFirstStrokeIDMatchesDevice(t *testing.T) {
	author := uuid.MustParse("d28f74d6-2b6c-53b0-88ca-733edf294fa5")
	f := NewPage(author, PaperPro)
	id, err := f.NewEditor(author).AddLine(Layer1NodeID, &LineValue{Tool: 17, ThicknessScale: 2, Timestamp: CrdtId{0, 1}})
	if err != nil {
		t.Fatal(err)
	}
	if id != (CrdtId{1, 16}) {
		t.Fatalf("first stroke id %v, device uses 1:16", id)
	}
}
