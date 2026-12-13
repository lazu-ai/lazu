package service

import (
	"github.com/lazu-ai/lazu/internal/common"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureRotationAcrossWriters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "requests.jsonl")
	start := func() *RotatingLogWriter {
		w := NewRotatingLogWriter(path, 3, nil)
		if err := w.Append([]byte("{}\n")); err != nil {
			t.Fatal(err)
		}
		return w
	}
	a, b := start(), start()
	if err := a.Append([]byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	c := start()
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) != 4 {
		t.Fatal(files)
	}
	active := 0
	for _, name := range files {
		if _, ok := parseRequestsLogTime(filepath.Base(name)); !ok {
			t.Fatal(name)
		}
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		ok, err := common.LockCapture(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			active++
		}
	}
	if active != 2 {
		t.Fatal(active)
	}
	b.Close()
	c.Close()
}
