package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/JtheGunner/omnishell/internal/module"
)

// RustCheck compares a cargo build's minimum toolchain with the rust-version
// its crate declares at the new tag. The zero value means the module does not
// build with cargo.
type RustCheck struct {
	// Declared is the manifest's minimum before the update.
	Declared string
	// Needed is the crate's rust-version; empty when it is not known.
	Needed string
	// Raised is true when the manifest's minimum was raised to Needed.
	Raised bool
	// Unknown says why Needed could not be determined.
	Unknown string
}

// cargoMinRe matches a cargo requirement with a minimum inside a requires list.
// Groups: 1 up to the version, 2 the version, 3 the closing quote.
var cargoMinRe = regexp.MustCompile(`("cargo>=)([0-9.]+)(")`)

// cargoBuild returns the fallback that builds with cargo and its declared
// minimum version. A cargo build without a minimum is not reported here:
// TestBuiltinCargoFallbacksDeclareCargo in modules/ rejects it.
func cargoBuild(m module.Manifest) (fb module.Fallback, minimum string, ok bool) {
	for _, fb := range m.Packages.Fallback {
		if len(fb.Run) == 0 || fb.Run[0] != "cargo" {
			continue
		}
		for _, raw := range fb.Requires {
			if req, err := module.ParseRequirement(raw); err == nil && req.Tool == "cargo" && req.Min != nil {
				return fb, strings.TrimPrefix(raw, "cargo>="), true
			}
		}
	}
	return module.Fallback{}, "", false
}

// checkRust looks up the Rust version the module's cargo build needs at newRef.
// A failed lookup is an error, because a crate that is not where the build
// expects it cannot be built; a crate that declares no version is Unknown.
func checkRust(m module.Manifest, newRef string, rel Releases) (RustCheck, error) {
	fb, declared, ok := cargoBuild(m)
	if !ok {
		return RustCheck{}, nil
	}
	check := RustCheck{Declared: declared}
	dir, err := crateDir(fb)
	if err != nil {
		check.Unknown = err.Error()
		return check, nil
	}
	if rel == nil {
		return RustCheck{}, errors.New("module builds with cargo but no release client was given")
	}
	read := func(path string) (cargoManifest, error) {
		var c cargoManifest
		data, err := rel.File(fb.Repo, newRef, path)
		if err != nil {
			return c, fmt.Errorf("read %s of %s %s: %w", path, fb.Repo, newRef, err)
		}
		if err := toml.Unmarshal(data, &c); err != nil {
			return c, fmt.Errorf("parse %s of %s %s: %w", path, fb.Repo, newRef, err)
		}
		return c, nil
	}
	crate, err := read(dir + "Cargo.toml")
	if err != nil {
		return RustCheck{}, err
	}
	if crate.Package == nil {
		check.Unknown = dir + "Cargo.toml has no [package]"
		return check, nil
	}
	value := crate.Package.RustVersion
	if inherited, ok := value.(map[string]any); ok && inherited["workspace"] == true {
		root := crate
		if dir != "" {
			if root, err = read("Cargo.toml"); err != nil {
				return RustCheck{}, err
			}
		}
		value = root.Workspace.Package.RustVersion
	}
	needed, ok := value.(string)
	if !ok {
		check.Unknown = dir + "Cargo.toml declares no rust-version"
		return check, nil
	}
	need, err := module.ParseRequirement("cargo>=" + needed)
	if err != nil {
		check.Unknown = fmt.Sprintf("unusable rust-version %q", needed)
		return check, nil
	}
	have, err := module.ParseRequirement("cargo>=" + declared)
	if err != nil {
		return RustCheck{}, err
	}
	if len(need.Min) == 3 && need.Min[2] == 0 {
		needed = strings.TrimSuffix(needed, ".0")
	}
	check.Needed = needed
	check.Raised = compare(need.Min, have.Min) > 0
	return check, nil
}

// cargoManifest is the part of a Cargo.toml that carries the Rust version. The
// value is a string, or {workspace = true} when the workspace root sets it.
type cargoManifest struct {
	Package *struct {
		RustVersion any `toml:"rust-version"`
	} `toml:"package"`
	Workspace struct {
		Package struct {
			RustVersion any `toml:"rust-version"`
		} `toml:"package"`
	} `toml:"workspace"`
}

// crateDir returns the directory `cargo install --path` builds, relative to the
// clone: empty for its root, otherwise with a trailing slash.
func crateDir(fb module.Fallback) (string, error) {
	for i, arg := range fb.Run {
		if arg != "--path" || i+1 == len(fb.Run) {
			continue
		}
		rel, ok := strings.CutPrefix(strings.TrimSuffix(fb.Run[i+1], "/")+"/", strings.TrimSuffix(fb.Dest, "/")+"/")
		if !ok {
			return "", fmt.Errorf("the build path %s is outside the clone", fb.Run[i+1])
		}
		return rel, nil
	}
	return "", errors.New("the build has no --path")
}

// rewriteCargoMin raises the cargo minimum of every [[packages.fallback]] table
// to version. It fails when there is none.
func rewriteCargoMin(manifest, version string) (string, error) {
	lines := strings.Split(manifest, "\n")
	inFallback, replaced := false, false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			inFallback = trimmed == fallbackHeader
			continue
		}
		if !inFallback || strings.HasPrefix(trimmed, "#") || !cargoMinRe.MatchString(line) {
			continue
		}
		lines[i] = cargoMinRe.ReplaceAllString(line, "${1}"+version+"${3}")
		replaced = true
	}
	if !replaced {
		return "", errors.New("no fallback requires a minimum cargo version")
	}
	return strings.Join(lines, "\n"), nil
}

// readmeCargoRe matches the cargo minimum in the README's prerequisites table.
var readmeCargoRe = regexp.MustCompile("(`cargo` ≥ )[0-9.]+")

// rewriteReadme applies every raised minimum to the module's row of the README
// prerequisites table. It fails when a raised module has no such row, so the
// table cannot silently go stale.
func rewriteReadme(readme string, changes []Change) (string, error) {
	lines := strings.Split(readme, "\n")
	for _, c := range changes {
		if !c.Rust.Raised {
			continue
		}
		found := false
		for i, line := range lines {
			if strings.HasPrefix(line, "|") && strings.Contains(line, "| `"+c.Module+"` ") && readmeCargoRe.MatchString(line) {
				lines[i] = readmeCargoRe.ReplaceAllString(line, "${1}"+c.Rust.Needed)
				found = true
			}
		}
		if !found {
			return "", fmt.Errorf("no prerequisites row for %s", c.Module)
		}
	}
	return strings.Join(lines, "\n"), nil
}

// rustSummary renders the pull request section on Rust versions, or nothing
// when no changed module builds with cargo.
func rustSummary(changes []Change) string {
	var b strings.Builder
	for _, c := range changes {
		switch {
		case c.Rust.Unknown != "":
			_, _ = fmt.Fprintf(&b, "- ⚠️ `%s`: not determined (%s). Check by hand that `cargo>=%s` is enough.\n", c.Module, c.Rust.Unknown, c.Rust.Declared)
		case c.Rust.Raised:
			_, _ = fmt.Fprintf(&b, "- `%s`: needs %s, raised `requires` from `cargo>=%s`.\n", c.Module, c.Rust.Needed, c.Rust.Declared)
		case c.Rust.Needed != "":
			_, _ = fmt.Fprintf(&b, "- `%s`: needs %s, covered by `cargo>=%s`.\n", c.Module, c.Rust.Needed, c.Rust.Declared)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n**Rust version** (`rust-version` of the crate at the new tag):\n" + b.String()
}
