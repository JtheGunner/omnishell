package module

import (
	"encoding/hex"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/BurntSushi/toml"
)

// RegistryMetaFile is the name of the record `registry install` writes into a
// module folder. Its presence marks the module as installed from a registry.
const RegistryMetaFile = ".registry.toml"

// RegistryMeta is the parsed content of a module's .registry.toml.
type RegistryMeta struct {
	// RegistryURL is the HTTPS location of the registry the module came from.
	RegistryURL string `toml:"registry_url"`
	// Version is the installed module version.
	Version string `toml:"version"`
	// ArchiveSHA256 is the lowercase hex SHA-256 of the downloaded archive.
	ArchiveSHA256 string `toml:"archive_sha256"`
	// Decisions holds the choices made when the module was installed.
	Decisions RegistryDecisions `toml:"decisions"`
	// Files lists every installed file with its hash and executable bit.
	Files []RegistryFile `toml:"files"`
}

// RegistryDecisions are the install-time choices.
type RegistryDecisions struct {
	// AllowHooks lifts the gate on hooks and fallbacks. Absent means false.
	AllowHooks bool `toml:"allow_hooks"`
}

// RegistryFile is the record of one installed file.
type RegistryFile struct {
	// Path is slash-separated and relative to the module folder.
	Path       string `toml:"path"`
	SHA256     string `toml:"sha256"`
	Executable bool   `toml:"executable"`
}

// ParseRegistryMeta strictly decodes and validates .registry.toml: unknown keys
// are rejected, like in the manifest.
func ParseRegistryMeta(data []byte) (RegistryMeta, error) {
	var m RegistryMeta
	md, err := toml.Decode(string(data), &m)
	if err != nil {
		return RegistryMeta{}, fmt.Errorf("parse %s: %w", RegistryMetaFile, err)
	}
	if u := md.Undecoded(); len(u) > 0 {
		return RegistryMeta{}, fmt.Errorf("parse %s: unknown key %s", RegistryMetaFile, u[0].String())
	}
	if err := validateRegistryMeta(m); err != nil {
		return RegistryMeta{}, fmt.Errorf("%s: %w", RegistryMetaFile, err)
	}
	return m, nil
}

func validateRegistryMeta(m RegistryMeta) error {
	u, err := url.Parse(m.RegistryURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("registry_url must be an https URL, got %q", m.RegistryURL)
	}
	if strings.TrimSpace(m.Version) == "" {
		return fmt.Errorf("version is required")
	}
	if !isSHA256Hex(m.ArchiveSHA256) {
		return fmt.Errorf("archive_sha256 must be 64 lowercase hex characters")
	}
	if len(m.Files) == 0 {
		return fmt.Errorf("files must list at least one installed file")
	}
	seen := map[string]bool{}
	for i, f := range m.Files {
		if !validRecordedPath(f.Path) {
			return fmt.Errorf("files[%d]: invalid path %q", i, f.Path)
		}
		if seen[f.Path] {
			return fmt.Errorf("files[%d]: duplicate path %q", i, f.Path)
		}
		seen[f.Path] = true
		if !isSHA256Hex(f.SHA256) {
			return fmt.Errorf("files[%d] (%s): sha256 must be 64 lowercase hex characters", i, f.Path)
		}
	}
	return nil
}

// validRecordedPath accepts only clean, relative, slash-separated paths that
// stay inside the module folder and do not name the record itself.
func validRecordedPath(p string) bool {
	if p == "" || p == RegistryMetaFile || strings.Contains(p, `\`) {
		return false
	}
	return path.Clean(p) == p && !path.IsAbs(p) && p != "." && p != ".." && !strings.HasPrefix(p, "../")
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
