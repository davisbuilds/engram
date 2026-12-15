package curate

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/davisbuilds/engram/internal/atomicfile"
	"github.com/davisbuilds/engram/internal/discover"
	"github.com/davisbuilds/engram/internal/lock"
)

// fileState is one file as the batch found it: a regular file's bytes and
// permission bits, or a symlink's target. Discovery follows a symlinked memory
// file and a save writes through the link, so a link that resolves to a regular
// file also records that file's bytes and permission bits (behind) to restore.
type fileState struct {
	data   []byte
	perm   fs.FileMode
	link   string
	behind bool
}

// snapshot records every file a curate batch could change under the canonical
// root, keyed by path relative to it. A batch writes memory files and
// tombstones, and which paths it touches depends on the order its operations
// run in, so the snapshot takes every file rather than predicting them.
type snapshot map[string]fileState

// PartialApplyError reports a batch that failed and could not be rolled back:
// canonical is left partly applied. Unrestored lists each path, relative to the
// root, that still differs from before the batch.
type PartialApplyError struct {
	Err        error
	Rollback   error
	Unrestored []string
}

func (e *PartialApplyError) Error() string {
	return e.Err.Error() + "; rollback failed, canonical is partly applied: " + e.Rollback.Error()
}

func (e *PartialApplyError) Unwrap() error { return e.Err }

// ErrLinkedHistory reports a canonical root whose tombstone directory is a
// symlink. A batch tombstones through that directory, but a binding and a
// rollback see only the link, so a change behind it would neither stale a plan
// nor be undone; curate refuses the store instead of following the link.
var ErrLinkedHistory = errors.New("the canonical tombstone directory is a symlink; curate keeps tombstones only in a directory inside the canonical root (replace the link with the directory it points to)")

// CheckHistory refuses a store whose tombstone directory is a symlink, whatever
// it points at (a directory, a file, or nothing). A missing root or tombstone
// directory is fine: forget creates the directory inside the root.
func CheckHistory(root string) error {
	p := filepath.Join(root, discover.ForgottenDir)
	info, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return err
	case info.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("%w: %s", ErrLinkedHistory, p)
	}
	return nil
}

// tracked reports whether a file belongs to the store: the apply lock and
// engram's write temporaries do not (walkTracked skips Git's metadata).
func tracked(d fs.DirEntry) bool {
	if !d.Type().IsRegular() && d.Type()&fs.ModeSymlink == 0 {
		return false
	}
	name := d.Name()
	temp := strings.HasPrefix(name, ".engram-") && strings.HasSuffix(name, ".tmp")
	return name != lock.Name && !temp
}

// walkTracked calls fn for each tracked file under root, skipping .git. A root
// that links to a directory is walked through the link, as discovery walks it.
// A tombstone directory that is a symlink fails the walk (ErrLinkedHistory), so
// nothing that binds or snapshots the store records the link alone.
func walkTracked(root string, fn func(rel, path string, d fs.DirEntry) error) error {
	return discover.WalkRoot(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		if rel == discover.ForgottenDir && d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrLinkedHistory, path)
		}
		if d.IsDir() {
			if rel == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !tracked(d) {
			return nil
		}
		return fn(rel, path, d)
	})
}

// takeSnapshot reads the files under root that a batch could change.
func takeSnapshot(root string) (snapshot, error) {
	s := snapshot{}
	err := walkTracked(root, func(rel, path string, d fs.DirEntry) error {
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			st := fileState{link: target}
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				st.data, st.perm, st.behind = data, info.Mode().Perm(), true
			}
			s[rel] = st
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		s[rel] = fileState{data: data, perm: info.Mode().Perm()}
		return nil
	})
	return s, err
}

// restore puts root back to the snapshot: a file the batch created is removed,
// and one it changed or removed is written back with its bytes and mode. It
// keeps going past a failure and reports every path it could not restore.
func (s snapshot) restore(root string) error {
	var failed []string
	var errs []error
	fail := func(rel string, err error) {
		failed = append(failed, rel)
		errs = append(errs, fmt.Errorf("%s: %w", rel, err))
	}
	var created []string
	if err := walkTracked(root, func(rel, _ string, _ fs.DirEntry) error {
		if _, ok := s[rel]; !ok {
			created = append(created, rel)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("list canonical for rollback: %w", err)
	}
	for _, rel := range created {
		if err := os.Remove(filepath.Join(root, rel)); err != nil {
			fail(rel, err)
		}
	}
	rels := make([]string, 0, len(s))
	for rel := range s {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	for _, rel := range rels {
		if err := s[rel].writeBack(filepath.Join(root, rel)); err != nil {
			fail(rel, err)
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("not restored: %s: %w", strings.Join(failed, ", "), errors.Join(errs...))
}

// changed lists each path, relative to root, that differs from the snapshot:
// created, removed, or holding other content.
func (s snapshot) changed(root string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	if err := walkTracked(root, func(rel, _ string, _ fs.DirEntry) error {
		seen[rel] = true
		if _, ok := s[rel]; !ok {
			out = append(out, rel)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for rel, f := range s {
		if !seen[rel] || !f.matches(filepath.Join(root, rel)) {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out, nil
}

// matches reports whether path already holds f.
func (f fileState) matches(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if f.link != "" {
		target, err := os.Readlink(path)
		if err != nil || info.Mode()&fs.ModeSymlink == 0 || target != f.link {
			return false
		}
		return !f.behind || f.contentMatches(path)
	}
	return info.Mode().IsRegular() && f.contentMatches(path)
}

// contentMatches reports whether the file at path, following a link, holds f's
// bytes and permission bits.
func (f fileState) contentMatches(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != f.perm {
		return false
	}
	cur, err := os.ReadFile(path)
	return err == nil && bytes.Equal(cur, f.data)
}

// writeBack makes path hold f, unless it already does.
func (f fileState) writeBack(path string) error {
	if f.matches(path) {
		return nil
	}
	if f.link != "" {
		if cur, err := os.Readlink(path); err != nil || cur != f.link {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if err := os.Symlink(f.link, path); err != nil {
				return err
			}
		}
		if !f.behind || f.contentMatches(path) {
			return nil
		}
		if err := atomicfile.Write(path, f.data); err != nil {
			return err
		}
		return os.Chmod(path, f.perm)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".engram-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(f.data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, f.perm); err != nil {
		return err
	}
	return os.Rename(name, path)
}
