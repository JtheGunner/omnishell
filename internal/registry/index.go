package registry

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/JtheGunner/omnishell/internal/module"
)

const maxModules = 10000

// Module is one module version offered by a registry.
type Module struct {
	ID      string `toml:"id"`
	Version string `toml:"version"`
	// Archive is the path as written in the index (relative to the registry URL).
	Archive string `toml:"archive"`
	SHA256  string `toml:"sha256"`
	// ArchiveURL is Archive resolved against the registry URL; always HTTPS on
	// the registry's host.
	ArchiveURL string `toml:"-"`
}

// Index is a verified registry index.
type Index struct {
	Sequence int64
	Expires  time.Time
	Modules  []Module
}

type rawIndex struct {
	Index struct {
		Sequence int64     `toml:"sequence"`
		Expires  time.Time `toml:"expires"`
	} `toml:"index"`
	Modules []Module `toml:"modules"`
}

// parseIndex decodes and validates index.toml content that has already passed
// the signature check. base is the registry URL. It does not look at the clock
// or at the stored sequence.
func parseIndex(data []byte, base *url.URL) (Index, error) {
	var r rawIndex
	md, err := toml.Decode(string(data), &r)
	if err != nil {
		return Index{}, indexErr("%s", err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return Index{}, indexErr("unknown key: %s", undecoded[0])
	}
	if r.Index.Sequence <= 0 {
		return Index{}, indexErr("index.sequence must be greater than 0")
	}
	if r.Index.Expires.IsZero() {
		return Index{}, indexErr("index.expires is required")
	}
	if len(r.Modules) > maxModules {
		return Index{}, indexErr("more than %d modules", maxModules)
	}
	seen := map[[2]string]bool{}
	for i := range r.Modules {
		m := &r.Modules[i]
		if !module.ValidID(m.ID) {
			return Index{}, indexErr("modules[%d].id %q does not match the module id pattern", i, m.ID)
		}
		if m.Version == "" {
			return Index{}, indexErr("modules[%d] (%s): version must not be empty", i, m.ID)
		}
		if !module.ValidVersion(m.Version) {
			return Index{}, fmt.Errorf("%w: %w: modules[%d] (%s): version %q must match [0-9A-Za-z][0-9A-Za-z.+-]* and be at most %d characters",
				ErrIndex, ErrVersion, i, m.ID, m.Version, module.MaxVersionLen)
		}
		key := [2]string{m.ID, m.Version}
		if seen[key] {
			return Index{}, indexErr("duplicate module %s version %s", m.ID, m.Version)
		}
		seen[key] = true
		if !module.ValidSHA256(m.SHA256) {
			return Index{}, indexErr("modules[%d] (%s): sha256 must be 64 lowercase hex characters", i, m.ID)
		}
		resolved, aerr := resolveArchive(base, m.Archive)
		if aerr != nil {
			return Index{}, indexErr("modules[%d] (%s): archive %v", i, m.ID, aerr)
		}
		m.ArchiveURL = resolved
	}
	return Index{Sequence: r.Index.Sequence, Expires: r.Index.Expires, Modules: r.Modules}, nil
}

type archiveError string

func (e archiveError) Error() string { return string(e) }

// resolveArchive resolves a relative archive path against the registry URL and
// insists the result is an HTTPS URL on the registry's own host.
func resolveArchive(base *url.URL, archive string) (string, error) {
	if archive == "" {
		return "", archiveError("must not be empty")
	}
	if strings.ContainsAny(archive, "\\\x00") || strings.HasPrefix(archive, "//") {
		return "", archiveError("must be a relative path")
	}
	ref, err := url.Parse(archive)
	if err != nil {
		return "", archiveError("is not a valid path")
	}
	if ref.Scheme != "" || ref.Host != "" || ref.User != nil {
		return "", archiveError("must be a relative path on the registry host")
	}
	for _, seg := range strings.Split(ref.Path, "/") {
		if seg == ".." {
			return "", archiveError("must not contain ..")
		}
	}
	root := *base
	if !strings.HasSuffix(root.Path, "/") {
		root.Path += "/"
	}
	resolved := root.ResolveReference(ref)
	if resolved.Scheme != "https" || resolved.Host != base.Host || resolved.User != nil {
		return "", archiveError("does not resolve to the registry host over https")
	}
	return resolved.String(), nil
}
