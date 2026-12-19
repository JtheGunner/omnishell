package engine

import (
	"fmt"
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

// checkRegistryModules adds one drift finding per registry module whose folder
// differs from its install record. Built-in and local modules are not checked.
func (e Engine) checkRegistryModules(add func(severity, code, message string)) {
	for _, m := range e.Registry.All() {
		if m.Registry == nil {
			continue
		}
		changes := module.RegistryFolderChanges(m.FS, *m.Registry)
		if len(changes) == 0 {
			continue
		}
		id := m.Manifest.Module.ID
		add(SeverityDrift, registryDriftCode+":"+id,
			fmt.Sprintf("registry module %q differs from its install record (%s); reinstall it with omnishell registry install",
				id, strings.Join(changes, "; ")))
	}
}
