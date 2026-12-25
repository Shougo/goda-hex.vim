package hex

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Shougo/goda.vim/sdk"
)

// expandHost expands every path to that of another file.
type expandHost struct {
	sdk.Host
	path string
}

func (h expandHost) Call(context.Context, string, ...any) (any, error) { return h.path, nil }

// A file that is there is opened as its name is: expand() of Vim matches
// "a[1].bin" with "a1.bin", and runs what is in backquotes.
func TestOpenName(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "a1.bin")
	for _, p := range []string{other, filepath.Join(dir, "a[1].bin")} {
		if err := os.WriteFile(p, []byte(filepath.Base(p)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{
		"a[1].bin":                     "a[1].bin",
		filepath.Join(dir, "a[1].bin"): "a[1].bin",
		"$NAME.bin":                    "a1.bin",
	} {
		a := &Args{Context: Context{Cwd: dir}, Options: Options{Path: path}, Buffer: NewBuffer()}
		if err := (&Plugin{}).open(t.Context(), expandHost{path: other}, a); err != nil {
			t.Fatal(err)
		}
		if got := string(a.Buffer.Bytes(0, a.Buffer.Size())); got != want {
			t.Errorf("%s: opened %s", path, got)
		}
	}
}
