// Package e2e runs the UI in a real Vim and Neovim: the scenario
// testdata/test.vim, with the binary of testbin.
package e2e

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Shougo/goda.vim/sdk/e2etest"
)

// setup builds the binary and the files, and returns the environment of
// the scenario.
func setup(t *testing.T) []string {
	t.Helper()
	dir := t.TempDir()
	bin := e2etest.Build(t, "goda-hex", "./testbin")
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	files := filepath.Join(dir, "files")
	if err := os.Mkdir(files, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(files, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.bin", []byte("Hello, world!\n\x00\x01\x02\xe3\x81\x82\xff"))
	write("b.bin", []byte("Hello, World!\n\x00\x01\x02\xe3\x81\x82"))
	var zb bytes.Buffer
	w := zip.NewWriter(&zb)
	f, _ := w.CreateHeader(&zip.FileHeader{Name: "a.txt", Method: zip.Store})
	f.Write([]byte("text"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	write("a.zip", zb.Bytes())
	return append(e2etest.Environ(),
		"GODA_VIM_DIR="+e2etest.ModuleDir(t, "github.com/Shougo/goda.vim"),
		"GODA_HEX_DIR="+root,
		"GODA_HEX_BINARY="+bin,
		"GODA_HEX_FILES="+files,
		"GODA_HEX_RESULT="+filepath.Join(dir, "result"),
	)
}

func run(t *testing.T, env []string, name string, args ...string) {
	t.Helper()
	e2etest.Run(t, env, "GODA_HEX_RESULT", name, args...)
}

func script(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("testdata/test.vim")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestVim(t *testing.T) {
	vim := e2etest.Editor(t, "GODA_VIM", "vim")
	env := setup(t)
	run(t, env, vim, "-N", "-u", "NONE", "-i", "NONE", "-n", "-es", "-S", script(t))
}

func TestNeovim(t *testing.T) {
	nvim := e2etest.Editor(t, "GODA_NVIM", "nvim")
	env := setup(t)
	run(t, env, nvim, "--headless", "--clean", "-n", "-S", script(t))
}
