package hex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T, content string, offset, length int64) (*Buffer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	b := NewBuffer()
	if err := b.Open(path, offset, length); err != nil {
		t.Fatal(err)
	}
	return b, path
}

func check(t *testing.T, b *Buffer, want string) {
	t.Helper()
	if got := string(b.Bytes(b.Offset(), b.Size())); got != want {
		t.Fatalf("buffer %q, want %q", got, want)
	}
}

func TestEditUndoRedo(t *testing.T) {
	b, _ := open(t, "abcdef", 0, 0)
	if err := b.Change(1, []byte("XY")); err != nil {
		t.Fatal(err)
	}
	check(t, b, "aXYdef")
	if c := b.Changed(); len(c) != 2 || !c[1] || !c[2] {
		t.Errorf("changed %v", c)
	}
	if err := b.Insert(6, []byte("!")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Remove(0, 1); err != nil {
		t.Fatal(err)
	}
	check(t, b, "XYdef!")
	if !b.Modified() {
		t.Error("not modified")
	}
	b.Undo()
	check(t, b, "aXYdef!")
	b.Undo()
	b.Undo()
	check(t, b, "abcdef")
	if b.Modified() {
		t.Error("modified after undoing all")
	}
	b.Redo()
	check(t, b, "aXYdef")
	if _, err := b.Remove(5, 2); err == nil {
		t.Error("a removal past the end")
	}
	if err := b.Change(5, []byte("FGH")); err != nil {
		t.Fatal(err)
	}
	check(t, b, "aXYdeFGH")
}

func TestSearchSubstitute(t *testing.T) {
	b, _ := open(t, strings.Repeat("-", 100)+"xxabyabzab", 100, 0)
	b2, _ := open(t, "0123456789xxabyabzab", 10, 0)
	if b2.Offset() != 10 || b2.Size() != 10 || string(b2.Bytes(10, 2)) != "xx" {
		t.Fatalf("offset %d size %d", b2.Offset(), b2.Size())
	}
	if at := b.Search(100, []int{'a', -1, 'y'}, true); at != 102 {
		t.Errorf("forward %d", at)
	}
	if at := b.Search(109, []int{'a', 'b'}, false); at != 108 {
		t.Errorf("backward %d", at)
	}
	if at := b.Search(100, []int{'q'}, true); at != -1 {
		t.Errorf("missing %d", at)
	}
	if n := b.Substitute(100, 10, []int{'a', 'b'}, []byte("C")); n != 3 {
		t.Errorf("substituted %d", n)
	}
	check(t, b, "xxCyCzC")
	b.Undo()
	check(t, b, "xxabyabzab")
}

func TestWriteResized(t *testing.T) {
	b, path := open(t, "0123456789", 2, 4)
	check(t, b, "2345")
	if err := b.Insert(4, []byte("ab")); err != nil {
		t.Fatal(err)
	}
	if err := b.Write(""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "0123ab456789" {
		t.Fatalf("file %q", got)
	}
	if _, err := b.Remove(2, 4); err != nil {
		t.Fatal(err)
	}
	if err := b.Write(""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "01456789" {
		t.Fatalf("file %q", got)
	}
	if b.Modified() {
		t.Error("modified after a write")
	}
	b.Resize(4)
	check(t, b, "45\x00\x00")
}

func TestOpenMissing(t *testing.T) {
	b := NewBuffer()
	if err := b.Open(filepath.Join(t.TempDir(), "none"), 0, 0); err != nil || b.Size() != 0 {
		t.Fatalf("%v %d", err, b.Size())
	}
	if err := b.Insert(0, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := b.Write(""); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(b.Path()); string(got) != "new" {
		t.Fatalf("file %q", got)
	}
}

func TestRemoveNothing(t *testing.T) {
	b, _ := open(t, "ab", 0, 0)
	if err := b.Change(0, []byte("X")); err != nil {
		t.Fatal(err)
	}
	if old, err := b.Remove(1, 0); err != nil || len(old) != 0 {
		t.Fatalf("Remove(1, 0) = %q, %v", old, err)
	}
	// Nothing to undo but the change.
	if left := b.Undo(); left != 0 {
		t.Errorf("%d steps left", left)
	}
	check(t, b, "ab")
}

func TestSubstituteWithNothing(t *testing.T) {
	b, _ := open(t, "aab", 0, 0)
	if n := b.Substitute(0, 3, []int{'a'}, nil); n != 2 {
		t.Errorf("%d replaced", n)
	}
	check(t, b, "b")
	b.Undo()
	check(t, b, "aab")
}

// A write to another file leaves the file of the buffer, and what is not
// written there.
func TestWriteOther(t *testing.T) {
	for _, offset := range []int64{0, 2} {
		b, path := open(t, "0123456789", offset, 4)
		if err := b.Insert(offset, []byte("ab")); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(t.TempDir(), "other")
		if err := os.WriteFile(other, []byte("something longer"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := b.Write(other); err != nil {
			t.Fatal(err)
		}
		want := string(b.Bytes(offset, b.Size()))
		if got, _ := os.ReadFile(other); string(got) != want {
			t.Errorf("offset %d: the other file %q, want %q", offset, got, want)
		}
		if !b.Modified() {
			t.Errorf("offset %d: not modified after a write to another file", offset)
		}
		if err := b.Write(""); err != nil {
			t.Fatal(err)
		}
		want = "0123456789"[:offset] + want + "0123456789"[offset+4:]
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("offset %d: the file %q, want %q", offset, got, want)
		}
	}
}

// The file of the buffer by another name is not another file.
func TestWriteLink(t *testing.T) {
	b, path := open(t, "0123456789", 2, 4)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	if err := b.Change(2, []byte("X")); err != nil {
		t.Fatal(err)
	}
	if err := b.Write(link); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "01X3456789" || b.Modified() {
		t.Errorf("file %q, modified %v", got, b.Modified())
	}
}

func TestModifiedAfterWrite(t *testing.T) {
	b, path := open(t, "ab", 0, 0)
	change := func(s string) {
		t.Helper()
		if err := b.Change(0, []byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	modified := func(want bool) {
		t.Helper()
		if got := b.Modified(); got != want {
			t.Errorf("modified %v, want %v (%q)", got, want, b.Bytes(0, b.Size()))
		}
	}
	change("X")
	if err := b.Write(""); err != nil {
		t.Fatal(err)
	}
	modified(false)
	b.Undo()
	modified(true)
	b.Redo()
	modified(false)
	b.Undo()
	change("Y")
	modified(true)
	b.Undo()
	modified(true)
	if err := b.Write(""); err != nil {
		t.Fatal(err)
	}
	modified(false)
	if got, _ := os.ReadFile(path); string(got) != "ab" {
		t.Errorf("file %q", got)
	}
}
