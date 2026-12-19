package module

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
)

// Source says where a module came from.
type Source string

const (
	SourceBuiltin Source = "builtin"
	SourceUser    Source = "user"
)

// Module is a manifest plus access to its folder contents.
type Module struct {
	Manifest Manifest
	FS       fs.FS  // rooted at the module folder
	Root     string // display path
	Source   Source
	// Registry is the install record of a module that came from a remote
	// registry; nil for built-in and local modules.
	Registry *RegistryMeta
}

// HooksGated reports whether the module's hooks and fallbacks are blocked: it
// came from a registry and the install did not allow them.
func (m Module) HooksGated() bool {
	return m.Registry != nil && !m.Registry.Decisions.AllowHooks
}

// Gated returns the module as the plan may use it: a gated module loses its
// fallbacks (its hooks are already hidden by HasHook and ReadHook). Any other
// module is returned unchanged. The receiver is not modified.
func (m Module) Gated() Module {
	if !m.HooksGated() {
		return m
	}
	m.Manifest.Packages.Fallback = nil
	return m
}

// Template returns the body of <shell>.tmpl, or ("", false, nil) if absent.
func (m Module) Template(shell string) (string, bool, error) {
	data, err := fs.ReadFile(m.FS, shell+".tmpl")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	return string(data), true, nil
}

// Cheatsheet returns the body of cheatsheet.tmpl, or ("", false, nil) if absent.
func (m Module) Cheatsheet() (string, bool, error) {
	data, err := fs.ReadFile(m.FS, "cheatsheet.tmpl")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	return string(data), true, nil
}

// HasHook reports whether hooks/<name>.sh exists.
// A gated registry module has no hooks.
func (m Module) HasHook(name string) bool {
	if m.HooksGated() {
		return false
	}
	_, err := fs.Stat(m.FS, path.Join("hooks", name+".sh"))
	return err == nil
}

// ReadHook returns the bytes of hooks/<name>.sh.
func (m Module) ReadHook(name string) ([]byte, error) {
	if m.HooksGated() {
		return nil, fmt.Errorf("hook %q of registry module is not allowed", name)
	}
	return fs.ReadFile(m.FS, path.Join("hooks", name+".sh"))
}
