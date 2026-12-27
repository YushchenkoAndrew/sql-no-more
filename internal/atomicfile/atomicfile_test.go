package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func onlyFiles(t *testing.T, dir string, want int) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != want {
		t.Fatalf("%d entries in the directory, want %d: %v", len(entries), want, entries)
	}
}

func TestWriteReplacesAndKeepsTheFilePrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, content := range []string{"new", "newer"} {
		if err := Write(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
		if got := read(t, path); got != content {
			t.Fatalf("content = %q", got)
		}
	}

	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v", info.Mode().Perm(), err)
	}
	onlyFiles(t, dir, 1)
}

func TestAFailedReplacementLeavesTheOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := Write(path, []byte("old")); err != nil {
		t.Fatal(err)
	}

	broken := errors.New("disk is gone")
	rename = func(temp, _ string) error {
		// The temporary file holds the secrets too: only the owner reads it.
		info, err := os.Stat(temp)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("temporary file mode = %v, %v", info.Mode().Perm(), err)
		}
		return broken
	}
	defer func() { rename = os.Rename }()

	if err := Write(path, []byte("new")); !errors.Is(err, broken) {
		t.Fatalf("err = %v", err)
	}
	if got := read(t, path); got != "old" {
		t.Fatalf("content = %q", got)
	}
	onlyFiles(t, dir, 1)
}

func TestWriteKeepsASymbolicLink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.toml")
	link := filepath.Join(dir, "link.toml")
	// The link is there before what it points to.
	if err := os.Symlink("real.toml", link); err != nil {
		t.Fatal(err)
	}

	for _, content := range []string{"first", "second"} {
		if err := Write(link, []byte(content)); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("the link was replaced: %v", err)
		}
		if got := read(t, real); got != content {
			t.Fatalf("content = %q", got)
		}
	}
	onlyFiles(t, dir, 2)
}

func TestWriteIntoAMissingDirectoryFails(t *testing.T) {
	if err := Write(filepath.Join(t.TempDir(), "no", "file"), []byte("x")); err == nil {
		t.Fatal("no error")
	}
}
