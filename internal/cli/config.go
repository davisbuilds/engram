package cli

import (
	"os"

	"github.com/davisbuilds/engram/internal/config"
	"github.com/davisbuilds/engram/internal/harness"
	"github.com/davisbuilds/engram/internal/machine"
)

// cmdConfig reports the resolved configuration and a per-harness readiness
// heuristic based on the configured home, engram toggle and native setting scan.
// It does not establish effective runtime settings or consumption. It is informational and
// always exits 0; the envelope's ok and each harness's `ready` carry the signal.
func cmdConfig(e *env, name string, _ []string) int {
	cfg, err := config.Load(e.config)
	if err != nil {
		e.emit(name, false, nil, nil, &RespError{Code: "config_load", Message: err.Error()}, nil)
		return exitError
	}

	claudeH := cfg.Harnesses[config.HarnessClaude]
	codexH := cfg.Harnesses[config.HarnessCodex]
	reports := []harness.Report{
		harness.CheckClaude(claudeH.Home, claudeH.Enabled()),
		harness.CheckCodex(codexH.Home, codexH.Enabled()),
	}

	canonExists := isDir(cfg.CanonicalRoot)
	var warns []string
	for _, h := range []string{config.HarnessClaude, config.HarnessCodex} {
		if cfg.Harnesses[h].Unlisted {
			warns = append(warns, h+": disabled because the config's harnesses: section does not list it")
		}
	}
	if !canonExists {
		warns = append(warns, "canonical_root "+cfg.CanonicalRoot+" does not exist yet (engram creates it on first write)")
	}
	machineID, merr := machine.Read()
	if merr != nil {
		warns = append(warns, "machine_id: "+merr.Error())
	}
	machinePath, _ := machine.Path()
	anyReady := false
	for _, r := range reports {
		if r.Ready {
			anyReady = true
		}
		for _, w := range r.Warnings {
			warns = append(warns, r.Harness+": "+w)
		}
	}

	e.emit(name, anyReady, map[string]any{
		"canonical_root":        cfg.CanonicalRoot,
		"canonical_root_exists": canonExists,
		"claude_shared_index":   claudeH.SharesIndex(),
		"machine_id":            machineID,
		"machine_id_path":       machinePath,
		"harnesses":             reports,
	}, warns, nil, nil)
	return exitOK
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// harnessWarnings returns the readiness warnings for an enabled harness, prefixed
// with the harness name, so sync can surface a not-set-up harness without failing.
func harnessWarnings(r harness.Report) []string {
	out := make([]string, 0, len(r.Warnings))
	for _, w := range r.Warnings {
		out = append(out, r.Harness+": "+w)
	}
	return out
}
