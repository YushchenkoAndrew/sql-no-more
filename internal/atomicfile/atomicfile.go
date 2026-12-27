// Package atomicfile replaces a file in one step: it holds the old content or
// the new one, never a part of either.
package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// rename is a variable for the tests of a replacement that fails.
var rename = os.Rename

// Write replaces path with data. The file is readable by its owner only, from
// the moment it exists, because these files can hold passwords. A path that is
// a symbolic link stays one: what it points to is replaced.
func Write(path string, data []byte) (err error) {
	target, err := resolve(path)
	if err != nil {
		return err
	}

	// In the same directory, so that the rename does not cross file systems.
	// CreateTemp makes the file with mode 0600.
	temp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create a temporary file for %s: %w", path, err)
	}

	defer func() {
		if err != nil {
			_ = temp.Close()
			_ = os.Remove(temp.Name())
		}
	}()

	if _, err = temp.Write(data); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	// Without this a crash can leave the new name with no content.
	if err = temp.Sync(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err = temp.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err = rename(temp.Name(), target); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}

	// The rename itself; a file system that cannot sync a directory is not a
	// failure, the file is in place.
	if dir, dirErr := os.Open(filepath.Dir(target)); dirErr == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}

	return nil
}

// resolve follows the symbolic links of path, also to a file that is not there.
func resolve(path string) (string, error) {
	for range 40 {
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return path, nil
		}

		next, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(next) {
			// A relative link starts where the link really is.
			dir, err := filepath.EvalSymlinks(filepath.Dir(path))
			if err != nil {
				return "", err
			}
			next = filepath.Join(dir, next)
		}
		path = next
	}

	return "", fmt.Errorf("%s: too many symbolic links", path)
}
