// Package atomicfile writes a file through a temporary file and a rename, so a
// crash leaves the target either fully prior or fully new.
package atomicfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const maxLinks = 40

// newFileMode is the mode of a file Write creates. Memory can be private, so a
// new file is readable by its owner only.
const newFileMode fs.FileMode = 0o600

// Write replaces path's content with data. A symlink at path is written
// through: its final target receives the content and the link stays a link.
// An existing file keeps its permission bits; a new one gets newFileMode. The
// directory of a path that is not a symlink is created as needed; a link's
// target directory must already exist.
func Write(path string, data []byte) error {
	target, linked, err := resolve(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	if !linked {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	perm := newFileMode
	info, err := os.Stat(target)
	switch {
	case err == nil:
		perm = info.Mode().Perm()
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	tmp, err := os.CreateTemp(dir, ".engram-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, target)
}

// resolve returns the file a write to path lands on, and whether path is a
// symlink. A link whose final target is missing resolves to that missing path
// inside the physical directory its link text leads to.
func resolve(path string) (string, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return path, false, nil
	}
	if err != nil {
		return "", false, err
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return path, false, nil
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real, true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", true, err
	}
	cur := path
	for range maxLinks {
		info, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return cur, true, nil
		}
		if err != nil {
			return "", true, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return cur, true, nil
		}
		link, err := os.Readlink(cur)
		if err != nil {
			return "", true, err
		}
		if !filepath.IsAbs(link) {
			link = filepath.Dir(cur) + string(filepath.Separator) + link
		}
		i := strings.LastIndexByte(link, filepath.Separator)
		dir, base := link[:i+1], link[i+1:]
		if base == "" || base == "." || base == ".." {
			return "", true, fmt.Errorf("%s: symlink does not name a file", path)
		}
		// WHY: The link text is resolved component by component, never cleaned
		// first: a ".." after a directory symlink climbs from where that link
		// leads, not from where it sits.
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", true, err
		}
		cur = filepath.Join(real, base)
	}
	return "", true, fmt.Errorf("%s: too many levels of symbolic links", path)
}
