package importer

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/davisbuilds/engram/internal/schema"
)

// staleAfter is how old a Codex MEMORY.md may be before import flags it as stale.
const staleAfter = 30 * 24 * time.Hour

// ImportCodex reads a Codex MEMORY.md, splits it into Task Groups, and maps each
// group to one canonical memory. A missing file yields an empty result.
func ImportCodex(memoryFile string) (Result, error) {
	res, _, err := ScanCodex(memoryFile)
	return res, err
}

func ScanCodex(memoryFile string) (Result, string, error) {
	// WHY: Scope derives from each Task Group's recorded `applies_to: cwd=<path>`, a
	// historical path that may not resolve on this machine, so a Codex import is
	// provisional (ScopeAuthoritative stays false): it preserves an existing
	// memory's scope rather than re-deriving it. See cli.decideImportScope.
	var res Result
	data, err := os.ReadFile(memoryFile)
	if errors.Is(err, os.ErrNotExist) {
		return res, "missing", nil
	}
	if err != nil {
		return res, "error", err
	}
	if fi, statErr := os.Stat(memoryFile); statErr == nil && time.Since(fi.ModTime()) > staleAfter {
		res.StaleWarning = true
	}
	if strings.TrimSpace(string(data)) == "" {
		return res, "empty", nil
	}
	groups := splitTaskGroups(string(data))
	if len(groups) == 0 {
		return res, "error", fmt.Errorf("%s: nonempty source has no recognized Task Group sections", memoryFile)
	}
	for _, g := range groups {
		if hasStandaloneCodexNoteMarker(g.body) {
			res.Skipped = append(res.Skipped, g.title)
			continue
		}
		body := withoutEchoes(g.body)
		if body != g.body && !hasContent(body) {
			res.Skipped = append(res.Skipped, g.title)
			continue
		}
		name := Slugify(g.title)
		if name == "" {
			res.Dropped = append(res.Dropped, Dropped{Source: g.title, Reason: "Task Group title yields an empty name"})
			continue
		}
		res.Memories = append(res.Memories, withHash(&schema.CanonicalMemory{
			Name:        name,
			Description: g.title,
			Type:        schema.TypeReference,
			Scope:       deriveCodexScope(body),
			Body:        body,
			Provenance:  schema.Provenance{Origin: "import:codex"},
		}))
	}
	clearAmbiguous(&res, codexSource)
	return res, "present", nil
}

// codexSource names a Codex candidate by its Task Group title, which import
// keeps verbatim as the description.
func codexSource(m *schema.CanonicalMemory) string { return m.Description }
