package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/JtheGunner/omnishell/internal/module"
)

// registryDriftCode is the finding code prefix for a registry module whose
// folder no longer matches its .registry.toml record.
const registryDriftCode = "registry-module-drift"

// IsRegistryDrift reports whether f is a registry-module drift finding.
func IsRegistryDrift(f Finding) bool {
	return strings.HasPrefix(f.Code, registryDriftCode+":")
}

// registryModuleChanges compares a registry module's folder with the per-file
// hashes and executable bits recorded at install time. It returns one sorted
// line per difference: changed, missing and additional files and a changed
// execute permission. The record itself is not an additional file. It reads
// only the module folder and needs no network.
func registryModuleChanges(m module.Module) []string {
	var changes []string
	recorded := make(map[string]module.RegistryFile, len(m.Registry.Files))
	for _, f := range m.Registry.Files {
		recorded[f.Path] = f
	}

	present := map[string]bool{}
	walkErr := fs.WalkDir(m.FS, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || p == module.RegistryMetaFile {
			return nil
		}
		present[p] = true
		rec, ok := recorded[p]
		if !ok {
			changes = append(changes, "additional file "+p)
			return nil
		}
		data, rerr := fs.ReadFile(m.FS, p)
		if rerr != nil {
			changes = append(changes, fmt.Sprintf("unreadable file %s (%v)", p, rerr))
			return nil
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != rec.SHA256 {
			changes = append(changes, "changed file "+p)
		}
		if info, serr := fs.Stat(m.FS, p); serr == nil {
			if exec := info.Mode().Perm()&0o111 != 0; exec != rec.Executable {
				changes = append(changes, fmt.Sprintf("execute permission of %s changed (recorded %t, found %t)", p, rec.Executable, exec))
			}
		}
		return nil
	})
	if walkErr != nil {
		changes = append(changes, fmt.Sprintf("module folder could not be read (%v)", walkErr))
	}

	for p := range recorded {
		if !present[p] {
			changes = append(changes, "missing file "+p)
		}
	}
	sort.Strings(changes)
	return changes
}

// checkRegistryModules adds one drift finding per registry module whose folder
// differs from its install record. Built-in and local modules are not checked.
func (e Engine) checkRegistryModules(add func(severity, code, message string)) {
	for _, m := range e.Registry.All() {
		if m.Registry == nil {
			continue
		}
		changes := registryModuleChanges(m)
		if len(changes) == 0 {
			continue
		}
		id := m.Manifest.Module.ID
		add(SeverityDrift, registryDriftCode+":"+id,
			fmt.Sprintf("registry module %q differs from its install record (%s); reinstall it with omnishell registry install",
				id, strings.Join(changes, "; ")))
	}
}
