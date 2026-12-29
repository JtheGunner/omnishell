package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/JtheGunner/omnishell/internal/module"
)

// Runner executes an external command and returns its stdout. Injectable so
// tests need neither git nor the network.
type Runner interface {
	Run(name string, args ...string) ([]byte, error)
}

// Change is one bumped fallback ref.
type Change struct {
	Module   string
	Repo     string
	Old, New string
	// Checksums is how many release asset checksums were re-pinned with the ref.
	Checksums int
	// Rust is the toolchain check of a module that builds with cargo.
	Rust RustCheck
}

// Failure is a module whose upstream could not be checked or rewritten.
type Failure struct {
	Module string
	Err    error
}

// Result is the outcome of one Update run.
type Result struct {
	Changes  []Change
	Failures []Failure
}

// Update bumps the fallback ref of every module under dir (one folder per
// module, each holding manifest.toml) to the latest stable upstream tag. A
// problem with one module is recorded and does not stop the others.
func Update(dir string, r Runner, rel Releases) (Result, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Result{}, fmt.Errorf("read %s: %w", dir, err)
	}
	var res Result
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		change, err := updateModule(filepath.Join(dir, id, "manifest.toml"), id, r, rel)
		switch {
		case err != nil:
			res.Failures = append(res.Failures, Failure{Module: id, Err: err})
		case change != nil:
			res.Changes = append(res.Changes, *change)
		}
	}
	return res, nil
}

// updateModule returns a nil Change when the module needs no change.
func updateModule(path, id string, r Runner, rel Releases) (*Change, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	m, err := module.ParseManifest(raw)
	if err != nil {
		return nil, err
	}
	if len(m.Packages.Fallback) == 0 {
		return nil, nil
	}
	fb := m.Packages.Fallback[0]
	if fb.Ref == "" {
		return nil, errors.New("fallback has no ref")
	}
	out, err := r.Run("git", "ls-remote", "--tags", "--refs", fb.Repo)
	if err != nil {
		return nil, fmt.Errorf("git ls-remote %s: %w", fb.Repo, err)
	}
	newRef, ok := selectTag(fb.Ref, parseTags(out))
	if !ok {
		return nil, nil
	}
	updated := string(raw)
	checksums := 0
	if release, ok := releaseEntry(m); ok {
		shas, err := releaseChecksums(release, newRef, rel)
		if err != nil {
			return nil, err
		}
		if updated, err = rewriteAssetSHAs(updated, shas); err != nil {
			return nil, err
		}
		checksums = len(shas)
	}
	updated, err = rewriteRefs(updated, fb.Ref, newRef)
	if err != nil {
		return nil, err
	}
	rust, err := checkRust(m, newRef, rel)
	if err != nil {
		return nil, err
	}
	if rust.Raised {
		if updated, err = rewriteCargoMin(updated, rust.Needed); err != nil {
			return nil, err
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(updated), info.Mode().Perm()); err != nil {
		return nil, err
	}
	return &Change{Module: id, Repo: fb.Repo, Old: fb.Ref, New: newRef, Checksums: checksums, Rust: rust}, nil
}

// releaseEntry returns the module's release fallback, if it has one.
func releaseEntry(m module.Manifest) (module.Fallback, bool) {
	for _, fb := range m.Packages.Fallback {
		if fb.Type == "release" {
			return fb, true
		}
	}
	return module.Fallback{}, false
}

// releaseChecksums returns the digest of every asset of the release entry at
// newRef, in manifest order. It fails, so nothing is written, when any asset
// has no digest.
func releaseChecksums(fb module.Fallback, newRef string, rel Releases) ([]string, error) {
	if rel == nil {
		return nil, errors.New("module has a release fallback but no release client was given")
	}
	digests, err := rel.AssetDigests(fb.Repo, newRef)
	if err != nil {
		return nil, fmt.Errorf("release digests for %s %s: %w", fb.Repo, newRef, err)
	}
	shas := make([]string, len(fb.Assets))
	for i, asset := range fb.Assets {
		assetURL, err := asset.RenderURL(newRef)
		if err != nil {
			return nil, fmt.Errorf("render asset url: %w", err)
		}
		name := path.Base(assetURL)
		sum, ok := digests[name]
		if !ok {
			return nil, fmt.Errorf("no sha256 digest for %s in %s %s", name, fb.Repo, newRef)
		}
		shas[i] = sum
	}
	return shas, nil
}

// parseTags extracts tag names from `git ls-remote --tags --refs` output.
func parseTags(out []byte) []string {
	var tags []string
	for _, line := range strings.Split(string(out), "\n") {
		_, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			continue
		}
		if tag, ok := strings.CutPrefix(ref, "refs/tags/"); ok {
			tags = append(tags, tag)
		}
	}
	return tags
}

// compatKey returns the leading components that must stay equal for a bump to
// count as compatible: the major version, or major.minor while the major is 0,
// where a minor bump is conventionally breaking.
func compatKey(nums []int) []int {
	if nums[0] == 0 && len(nums) > 1 {
		return nums[:2]
	}
	return nums[:1]
}

// sameMajor reports whether there is at least one change and every change stays
// within its compatibility line (see compatKey), none re-pins release checksums,
// which only a human review can vouch for, and none needs an unknown Rust
// version. Auto-merge is only requested in that case.
func sameMajor(changes []Change) bool {
	if len(changes) == 0 {
		return false
	}
	for _, c := range changes {
		if c.Checksums > 0 {
			return false // re-pinned checksums always need a human review
		}
		if c.Rust.Unknown != "" {
			return false // somebody has to look up the toolchain
		}
		oldV, okOld := parseTag(c.Old)
		newV, okNew := parseTag(c.New)
		if !okOld || !okNew || compare(compatKey(oldV.nums), compatKey(newV.nums)) != 0 {
			return false
		}
	}
	return true
}

// summary renders the pull request body. It is empty when there is nothing to
// report.
func summary(res Result) string {
	if len(res.Changes) == 0 && len(res.Failures) == 0 {
		return ""
	}
	var b strings.Builder
	if len(res.Changes) > 0 {
		b.WriteString("Bumps the pinned fallback tags of the built-in modules to the latest stable upstream release.\n\n")
		b.WriteString("| Module | Old | New |\n| --- | --- | --- |\n")
		for _, c := range res.Changes {
			_, _ = fmt.Fprintf(&b, "| `%s` | `%s` | `%s` |\n", c.Module, c.Old, c.New)
		}
		var repinned []string
		for _, c := range res.Changes {
			if c.Checksums > 0 {
				repinned = append(repinned, "`"+c.Module+"`")
			}
		}
		if len(repinned) > 0 {
			_, _ = fmt.Fprintf(&b, "\nRelease checksums were re-pinned from the per-asset digests GitHub reports for: %s. Review them like any other pinned value.\n", strings.Join(repinned, ", "))
		}
		b.WriteString(rustSummary(res.Changes))
		b.WriteString("\n**Before merging:** check that each module's `requires` still lists the other build tools the new tag needs (for example `cmake`). CI does not build the fallbacks.\n")
	}
	if len(res.Failures) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("**Could not check:**\n")
		for _, f := range res.Failures {
			_, _ = fmt.Fprintf(&b, "- `%s`: %v\n", f.Module, f.Err)
		}
	}
	return b.String()
}
