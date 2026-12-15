// Package machine identifies the machine engram runs on with a random ID kept
// outside the canonical store, in the user's state directory. The store is
// cloned to other machines; the ID is not, so a memory's recorded import
// machine tells the machine that holds its native original from every other.
package machine

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Path is the machine ID file: $XDG_STATE_HOME/engram/machine-id, or
// ~/.local/state/engram/machine-id when XDG_STATE_HOME is unset.
func Path() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "engram", "machine-id"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "engram", "machine-id"), nil
}

// Read returns this machine's ID, or "" when none has been assigned.
func Read() (string, error) {
	path, err := Path()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(data))
	if !valid(id) {
		return "", fmt.Errorf("%s does not hold an engram machine ID", path)
	}
	return id, nil
}

// Ensure returns this machine's ID, assigning a new random one when none
// exists. Concurrent callers agree on one ID: the file is linked into place
// only if absent.
func Ensure() (string, error) {
	if id, err := Read(); err != nil || id != "" {
		return id, err
	}
	path, err := Path()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".machine-id-*.tmp")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.WriteString(hex.EncodeToString(raw) + "\n"); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Link(name, path); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	return Read()
}

func valid(id string) bool {
	if len(id) != 32 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
