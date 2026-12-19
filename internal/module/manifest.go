// Package module parses module manifests, validates option schemas, exposes
// module folders, and builds the registry of built-in + user modules.
package module

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

// ManifestSchemaVersion is the manifest schema version this build understands.
const ManifestSchemaVersion = 1

var idRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// ValidID reports whether id matches the manifest module id pattern.
func ValidID(id string) bool { return idRe.MatchString(id) }

// MaxVersionLen bounds a registry-supplied module version.
const MaxVersionLen = 64

var versionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]*$`)

// ValidVersion reports whether v is a safe version string: ASCII letters,
// digits, dot, plus and hyphen, starting with a letter or digit, at most
// MaxVersionLen long. Versions that come from a registry must pass it before
// they are shown, compared or written anywhere.
func ValidVersion(v string) bool { return len(v) <= MaxVersionLen && versionRe.MatchString(v) }

// ValidSHA256 reports whether s is a SHA-256 digest as 64 lowercase hex characters.
func ValidSHA256(s string) bool { return sha256Re.MatchString(s) }

// ModuleMeta is the [module] table.
type ModuleMeta struct {
	ID          string `toml:"id"`
	Name        string `toml:"name"`
	Description string `toml:"description"`
	// Homepage is an optional link to the upstream project this module
	// installs (e.g. its GitHub repo). Empty for config-only modules or
	// modules that bundle several tools with no single upstream home.
	Homepage string `toml:"homepage"`
	Version  string `toml:"version"`
	Schema   int    `toml:"schema"`
}

// Fallback is one [[packages.fallback]] entry. Run is an argv array (each
// element is rendered as a template) so a VendorDir containing spaces does not
// break the command. Requires lists tools the Run step needs ("cargo>=1.85",
// "cmake"); they are checked before the clone. Ref optionally pins the clone
// to a tag or branch; empty clones the repository's default branch. A
// type = "release" entry instead names the installed binary (Bin) and one
// download per OS and architecture (Assets); see release.go. Replaces names
// the manager packages the entry stands in for; the module's other packages
// are still installed by the manager. Empty means the entry replaces the whole
// package list.
type Fallback struct {
	Type     string   `toml:"type"`
	Repo     string   `toml:"repo"`
	Dest     string   `toml:"dest"`
	Ref      string   `toml:"ref"`
	Run      []string `toml:"run"`
	Requires []string `toml:"requires"`
	Bin      string   `toml:"bin"`
	Assets   []Asset  `toml:"assets"`
	Replaces []string `toml:"replaces"`
}

// All returns every package name the manifest lists for any manager.
func (p Packages) All() []string {
	var out []string
	for _, list := range [][]string{p.Brew, p.Apt, p.Dnf, p.Pacman, p.Zypper, p.Apk} {
		out = append(out, list...)
	}
	return out
}

// Packages is the [packages] table.
type Packages struct {
	Brew     []string   `toml:"brew"`
	Apt      []string   `toml:"apt"`
	Dnf      []string   `toml:"dnf"`
	Pacman   []string   `toml:"pacman"`
	Zypper   []string   `toml:"zypper"`
	Apk      []string   `toml:"apk"`
	Fallback []Fallback `toml:"fallback"`
}

// ForManager returns the package list for a manager name ("brew", "apt", ...).
func (p Packages) ForManager(name string) []string {
	switch name {
	case "brew":
		return p.Brew
	case "apt":
		return p.Apt
	case "dnf":
		return p.Dnf
	case "pacman":
		return p.Pacman
	case "zypper":
		return p.Zypper
	case "apk":
		return p.Apk
	default:
		return nil
	}
}

// OptionSchema describes one [options.<key>] entry.
type OptionSchema struct {
	Type    string   `toml:"type"`
	Default any      `toml:"default"`
	Help    string   `toml:"help"`
	Values  []string `toml:"values"`
	// Pattern, when non-empty, is a regexp every accepted value of a
	// type = "string" option must match. It exists so an option whose value
	// lands in shell command position can be constrained to an identifier.
	Pattern string `toml:"pattern"`
}

var patternCache sync.Map // pattern string -> *regexp.Regexp

// compilePattern compiles p once and caches the result.
func compilePattern(p string) (*regexp.Regexp, error) {
	if v, ok := patternCache.Load(p); ok {
		return v.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return nil, err
	}
	patternCache.Store(p, re)
	return re, nil
}

// Manifest is a parsed manifest.toml.
type Manifest struct {
	Module    ModuleMeta              `toml:"module"`
	Platforms []string                `toml:"platforms"`
	Shells    []string                `toml:"shells"`
	Requires  []string                `toml:"requires"`
	After     []string                `toml:"after"`
	Conflicts []string                `toml:"conflicts"`
	Packages  Packages                `toml:"packages"`
	Options   map[string]OptionSchema `toml:"options"`
}

// ManifestError is a structured manifest validation error.
type ManifestError struct {
	ID    string
	Field string
	Msg   string
}

func (e ManifestError) Error() string {
	return fmt.Sprintf("module %q: %s: %s", e.ID, e.Field, e.Msg)
}

// ParseManifest strictly decodes manifest TOML.
func ParseManifest(data []byte) (Manifest, error) {
	var m Manifest
	md, err := toml.Decode(string(data), &m)
	if err != nil {
		return Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	if u := md.Undecoded(); len(u) > 0 {
		return Manifest{}, fmt.Errorf("parse manifest: unknown key %s", u[0].String())
	}
	if m.Options == nil {
		m.Options = map[string]OptionSchema{}
	}
	return m, nil
}

// fallbackRefRe keeps a ref from being read as a git option or shell syntax: it
// must start with an alphanumeric character and use only a conservative set.
var fallbackRefRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+/-]*$`)

// fallbackObjectIDRe matches full or abbreviated hexadecimal object ids (7 to
// 64 digits, covering SHA-1 and SHA-256). A shorter run stays allowed so tags
// such as "2024" keep working.
var fallbackObjectIDRe = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// fallbackRefNamespaces are first path segments that name a forge's review
// refs or git's full ref namespace rather than a tag or branch.
var fallbackRefNamespaces = map[string]bool{
	"refs": true, "pull": true, "merge-requests": true, "changes": true,
}

// maxFallbackRefLen caps the length of a fallback ref.
const maxFallbackRefLen = 128

// ValidFallbackRef reports whether ref is acceptable as a fallback's pin. The
// ref flows into a git checkout and into release URLs, and `registry update`
// lets it change without a new approval, so it must not be able to steer a
// path: every "/"-separated segment is non-empty and neither "." nor "..", and
// ".." never appears. The ref must name a real tag or branch: full ref names
// ("refs/..."), review refs ("pull/...", "merge-requests/...", "changes/...")
// and object ids (7 to 64 hex digits) are rejected, so install and update
// resolve the same state. An empty ref (no pin) is valid here.
func ValidFallbackRef(ref string) bool {
	if ref == "" {
		return true
	}
	if len(ref) > maxFallbackRefLen || !fallbackRefRe.MatchString(ref) || strings.Contains(ref, "..") {
		return false
	}
	segments := strings.Split(ref, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." {
			return false
		}
	}
	return (len(segments) == 1 || !fallbackRefNamespaces[segments[0]]) && !fallbackObjectIDRe.MatchString(ref)
}

var validOptionTypes = map[string]bool{
	"bool": true, "string": true, "int": true,
	"enum": true, "list<string>": true, "list<enum>": true,
}

func subsetOf(vals []string, allowed map[string]bool) (string, bool) {
	for _, v := range vals {
		if !allowed[v] {
			return v, false
		}
	}
	return "", true
}

// ValidateManifest enforces the manifest rules from the spec.
func ValidateManifest(m Manifest) error {
	id := m.Module.ID
	e := func(field, msg string) error { return ManifestError{ID: id, Field: field, Msg: msg} }

	if !idRe.MatchString(id) {
		return e("module.id", "must match ^[a-z][a-z0-9-]*$")
	}
	if m.Module.Version == "" {
		return e("module.version", "must not be empty")
	}
	if m.Module.Schema != ManifestSchemaVersion {
		return e("module.schema", fmt.Sprintf("must be %d", ManifestSchemaVersion))
	}
	if len(m.Platforms) == 0 {
		return e("platforms", "must list at least one of macos, linux")
	}
	if bad, ok := subsetOf(m.Platforms, map[string]bool{"macos": true, "linux": true}); !ok {
		return e("platforms", "unknown platform "+bad)
	}
	if len(m.Shells) == 0 {
		return e("shells", "must list at least one of zsh, bash")
	}
	if bad, ok := subsetOf(m.Shells, map[string]bool{"zsh": true, "bash": true}); !ok {
		return e("shells", "unknown shell "+bad)
	}
	requireSet := toSet(m.Requires)
	for _, c := range m.Conflicts {
		if !idRe.MatchString(c) {
			return e("conflicts", "must match ^[a-z][a-z0-9-]*$: "+c)
		}
		if c == id {
			return e("conflicts", "a module cannot conflict with itself")
		}
		if requireSet[c] {
			return e("conflicts", "id "+c+" is in both requires and conflicts")
		}
	}
	for i, fb := range m.Packages.Fallback {
		if msg := fallbackProblem(fb); msg != "" {
			return e(fmt.Sprintf("packages.fallback[%d]", i), msg)
		}
	}
	for i, fb := range m.Packages.Fallback {
		for _, req := range fb.Requires {
			if _, err := ParseRequirement(req); err != nil {
				return e(fmt.Sprintf("packages.fallback[%d].requires", i), err.Error())
			}
		}
	}
	listed := toSet(m.Packages.All())
	for i, fb := range m.Packages.Fallback {
		for _, name := range fb.Replaces {
			if !listed[name] {
				return e(fmt.Sprintf("packages.fallback[%d].replaces", i),
					"not a package of any manager: "+name)
			}
		}
	}
	for _, fb := range m.Packages.Fallback {
		if !ValidFallbackRef(fb.Ref) {
			return e("packages.fallback.ref", fmt.Sprintf("must match %s, be at most %d characters and have no empty, \".\" or \"..\" path segment, must not start with refs/, pull/, merge-requests/ or changes/ and must not be a hexadecimal object id (7 to 64 digits): %s",
				fallbackRefRe.String(), maxFallbackRefLen, fb.Ref))
		}
	}
	for key, opt := range m.Options {
		if !validOptionTypes[opt.Type] {
			return e("options."+key+".type", "unknown type "+opt.Type)
		}
		if (opt.Type == "enum" || opt.Type == "list<enum>") && len(opt.Values) == 0 {
			return e("options."+key+".values", "enum types require a non-empty values list")
		}
		if opt.Pattern != "" {
			if opt.Type != "string" && opt.Type != "list<string>" {
				return e("options."+key+".pattern", "pattern is only valid for type = \"string\" or \"list<string>\"")
			}
			if _, perr := compilePattern(opt.Pattern); perr != nil {
				return e("options."+key+".pattern", "invalid regexp: "+perr.Error())
			}
		}
		if err := checkDefault(opt); err != nil {
			return e("options."+key+".default", err.Error())
		}
	}
	return nil
}

func checkDefault(opt OptionSchema) error {
	if opt.Default == nil {
		return nil
	}
	switch opt.Type {
	case "bool":
		if _, ok := opt.Default.(bool); !ok {
			return fmt.Errorf("must be a boolean")
		}
	case "int":
		switch opt.Default.(type) {
		case int, int64:
		default:
			return fmt.Errorf("must be an integer")
		}
	case "string":
		if _, ok := opt.Default.(string); !ok {
			return fmt.Errorf("must be a string")
		}
	case "enum":
		s, ok := opt.Default.(string)
		if !ok {
			return fmt.Errorf("must be a string in values")
		}
		if _, in := subsetOf([]string{s}, toSet(opt.Values)); !in {
			return fmt.Errorf("%q is not in values", s)
		}
	case "list<string>", "list<enum>":
		list, ok := toStringSlice(opt.Default)
		if !ok {
			return fmt.Errorf("must be a list")
		}
		if opt.Type == "list<string>" {
			for _, v := range list {
				if err := checkPattern(opt, v); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func toSet(vals []string) map[string]bool {
	s := make(map[string]bool, len(vals))
	for _, v := range vals {
		s[v] = true
	}
	return s
}

func toStringSlice(v any) ([]string, bool) {
	switch x := v.(type) {
	case []string:
		return x, true
	case []any:
		out := make([]string, 0, len(x))
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		return nil, false
	}
}
