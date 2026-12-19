package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/JtheGunner/omnishell/internal/config"
	"github.com/JtheGunner/omnishell/internal/engine"
	"github.com/JtheGunner/omnishell/internal/modarchive"
	"github.com/JtheGunner/omnishell/internal/module"
	"github.com/JtheGunner/omnishell/internal/pkgmgr"
	"github.com/JtheGunner/omnishell/internal/registry"
	"github.com/JtheGunner/omnishell/internal/selfupdate"
)

// RegistryDeps are the outside-world seams of `registry install`. A nil field
// uses the real implementation; tests inject fakes so nothing touches the
// network or the terminal.
type RegistryDeps struct {
	// HTTPClient fetches index.toml and its signature.
	HTTPClient registry.HTTPClient
	// Downloader fetches the module archive; nil binds one to the registry host.
	Downloader pkgmgr.Downloader
	// Now is the clock for the index expiry check.
	Now func() time.Time
	// StdinIsTerminal reports whether the confirmation can be asked.
	StdinIsTerminal func() bool
}

var registryDeps RegistryDeps

// SetRegistryDepsForTest replaces the registry seams. The zero value restores
// the real ones.
func SetRegistryDepsForTest(d RegistryDeps) { registryDeps = d }

func (d RegistryDeps) client() registry.HTTPClient {
	if d.HTTPClient != nil {
		return d.HTTPClient
	}
	return registry.NewHTTPClient(30 * time.Second)
}

func (d RegistryDeps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d RegistryDeps) stdinIsTerminal() bool {
	if d.StdinIsTerminal != nil {
		return d.StdinIsTerminal()
	}
	return term.IsTerminal(os.Stdin.Fd())
}

func newRegistryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "registry",
		Short: "Install and update modules from a remote module registry",
	}
	cmd.AddCommand(newRegistryInstallCmd(), newRegistryUpdateCmd())
	return cmd
}

type registryInstallOptions struct {
	id             string
	registryName   string
	version        string
	allowHooks     bool
	override       bool
	allowDowngrade bool
	yes            bool
}

func newRegistryInstallCmd() *cobra.Command {
	var o registryInstallOptions
	cmd := &cobra.Command{
		Use:   "install <id>",
		Short: "Install a module from a registry after showing exactly what it contains",
		Long: `Download a module from a registry pinned in config.toml ([registries]), verify
its signature and checksum, and show what would land on your system: packages,
fallbacks, hooks and the full text of every file, with control characters,
invisible Unicode and invalid UTF-8 shown as escapes. After you confirm, the
module is placed in modules/<id>/ together with a .registry.toml record and can
be enabled like a user module.

Hooks and fallbacks run only with --allow-hooks. That is no sandbox: they run
with your privileges. Without the flag the module is installed but they are
skipped.

A hand-written local module with the same id is never replaced. A built-in id
needs --override, and an older version than the installed one needs
--allow-downgrade. --yes skips only the confirmation; it never enables those
flags. Without --yes the command needs a terminal.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.id = args[0]
			return runRegistryInstall(cmd, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.registryName, "registry", "", "registry name or URL to use when several offer the module")
	f.StringVar(&o.version, "version", "", "install this version instead of the newest one")
	f.BoolVar(&o.allowHooks, "allow-hooks", false, "let the module's hooks and fallbacks run (no sandbox)")
	f.BoolVar(&o.override, "override", false, "allow replacing a built-in module with the same id")
	f.BoolVar(&o.allowDowngrade, "allow-downgrade", false, "allow installing an older version than the installed one")
	f.BoolVarP(&o.yes, "yes", "y", false, "skip the confirmation (the preview is still printed)")
	return cmd
}

// candidate is one registry that offers the requested module version.
type candidate struct {
	name string
	cfg  config.RegistryConfig
	mod  registry.Module
}

// escapedError renders its message through escapeInline, so no text that came
// from a registry (index, manifest, HTTP errors) can forge terminal output. It
// unwraps, so exit-code classification still sees the original error.
type escapedError struct{ err error }

func (e escapedError) Error() string { return escapeInline(e.err.Error()) }
func (e escapedError) Unwrap() error { return e.err }

func runRegistryInstall(cmd *cobra.Command, o registryInstallOptions) error {
	if err := installFromRegistry(cmd, o); err != nil {
		return escapedError{err}
	}
	return nil
}

func installFromRegistry(cmd *cobra.Command, o registryInstallOptions) error {
	out := cmd.OutOrStdout()
	errOut := cmd.ErrOrStderr()
	deps := registryDeps

	if !module.ValidID(o.id) {
		return fmt.Errorf("%q is not a valid module id", o.id)
	}
	if !o.yes && !deps.stdinIsTerminal() {
		return errors.New("no terminal to ask for confirmation: run it in a terminal or pass --yes (which never enables --allow-hooks, --override or --allow-downgrade)")
	}

	e, cfgPath, _, err := buildQueryEngine(out, errOut)
	if err != nil {
		return err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			_, _ = fmt.Fprintln(errOut, "run 'omnishell init' first")
		}
		return err
	}
	if len(cfg.Registries) == 0 {
		return config.Error{Path: cfgPath, Msg: "no [registries] configured; add one before installing from a registry"}
	}

	configDir := e.Platform.ConfigDir
	target := filepath.Join(configDir, "modules", o.id)

	if isBuiltinID(e.Registry, o.id) && !o.override {
		return fmt.Errorf("%q is a built-in module; installing it from a registry replaces it, which needs --override", o.id)
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	c, err := selectCandidate(ctx, deps, cfg, o, filepath.Join(configDir, registry.StateFileName))
	if err != nil {
		return err
	}
	if err := checkTarget(target, c, o.allowDowngrade); err != nil {
		return err
	}

	archivePath, err := modarchive.Fetch(deps.Downloader, c.cfg.URL, c.mod.ArchiveURL, c.mod.SHA256, target)
	if err != nil {
		return fmt.Errorf("fetch %s %s from %s: %w", c.mod.ID, c.mod.Version, c.name, err)
	}
	defer func() { _ = os.Remove(archivePath) }()

	tmpDir, err := modarchive.NewTempDir(target)
	if err != nil {
		return err
	}
	// After a successful Install tmpDir no longer exists and this is a no-op.
	defer func() { _ = os.RemoveAll(tmpDir) }()
	files, err := modarchive.Extract(archivePath, tmpDir)
	if err != nil {
		return fmt.Errorf("unpack %s %s: %w", c.mod.ID, c.mod.Version, err)
	}

	// The preview reads the very files Install swaps in.
	loaded, mf, err := loadExtracted(tmpDir, files, c)
	if err != nil {
		return err
	}
	printPreview(out, installPreview{
		RegistryName: c.name,
		RegistryURL:  c.cfg.URL,
		Version:      c.mod.Version,
		ArchiveSHA:   c.mod.SHA256,
		Manifest:     mf,
		Files:        loaded,
		AllowHooks:   o.allowHooks,
	})

	if !o.yes && !promptFn(fmt.Sprintf("Install %s %s from %s?", escapeInline(o.id), escapeInline(c.mod.Version), escapeInline(c.name))) {
		return engine.ErrAborted
	}

	if err := writeRegistryMeta(tmpDir, c, loaded, o.allowHooks); err != nil {
		return err
	}
	if err := modarchive.Install(tmpDir, target); err != nil {
		return fmt.Errorf("install %s: %w", o.id, err)
	}

	_, _ = fmt.Fprintf(out, "Installed %s %s in %s\n", escapeInline(o.id), escapeInline(c.mod.Version), escapeInline(target))
	hooks, fallbacks := installPreview{Files: loaded, Manifest: mf}.hooksAndFallbacks()
	if !o.allowHooks && (len(hooks) > 0 || fallbacks > 0) {
		_, _ = fmt.Fprintln(out, "Its hooks and fallbacks will not run. Reinstall with --allow-hooks to let them run (no sandbox).")
	}
	_, _ = fmt.Fprintf(out, "Enable it with: omnishell enable %s\n", escapeInline(o.id))
	return nil
}

// isBuiltinID reports whether id names a built-in module, including one that a
// user folder currently overrides.
func isBuiltinID(reg module.Registry, id string) bool {
	if m, ok := reg.Get(id); ok && m.Source == module.SourceBuiltin {
		return true
	}
	return slices.Contains(reg.Overrides(), id)
}

// selectCandidate fetches the verified index of every eligible registry and
// returns the single registry module that matches. Several matching registries
// are an error: the user picks one with --registry.
func selectCandidate(ctx context.Context, deps RegistryDeps, cfg config.Config, o registryInstallOptions, statePath string) (candidate, error) {
	what := o.id
	if o.version != "" {
		what += " version " + o.version
	}
	return selectCandidateWith(ctx, deps, cfg, o.registryName, what, statePath,
		func(mods []registry.Module) (registry.Module, bool, error) { return pickVersion(mods, o.id, o.version) })
}

// noCandidateError means no eligible registry offered what was asked for.
type noCandidateError struct{ what string }

func (e noCandidateError) Error() string { return "no registry offers " + e.what }

// selectCandidateWith is selectCandidate with the choice of module entry left
// to pick, which returns false when a registry offers nothing suitable.
func selectCandidateWith(ctx context.Context, deps RegistryDeps, cfg config.Config, registryName, what, statePath string,
	pick func([]registry.Module) (registry.Module, bool, error)) (candidate, error) {
	names := make([]string, 0, len(cfg.Registries))
	for name, rc := range cfg.Registries {
		if registryName == "" || registryName == name || registryName == rc.URL {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return candidate{}, fmt.Errorf("no registry named or located at %q in [registries]", registryName)
	}

	var found []candidate
	for _, name := range names {
		rc := cfg.Registries[name]
		idx, err := registry.FetchIndex(ctx, deps.client(), registry.Source{URL: rc.URL, Keys: rc.Keys}, statePath, deps.now())
		if err != nil {
			return candidate{}, fmt.Errorf("registry %s: %w", name, err)
		}
		m, ok, err := pick(idx.Modules)
		if err != nil {
			return candidate{}, fmt.Errorf("registry %s: %w", name, err)
		}
		if ok {
			found = append(found, candidate{name: name, cfg: rc, mod: m})
		}
	}
	switch len(found) {
	case 0:
		return candidate{}, noCandidateError{what}
	case 1:
		return found[0], nil
	}
	var list []string
	for _, c := range found {
		list = append(list, fmt.Sprintf("%s (%s)", c.name, c.cfg.URL))
	}
	return candidate{}, fmt.Errorf("several registries offer %s: %s; choose one with --registry <name-or-url>", what, strings.Join(list, ", "))
}

// pickVersion returns the requested version of id, or the highest semantic
// version when none is requested. Versions that are not semantic versions can
// only be picked explicitly.
func pickVersion(mods []registry.Module, id, version string) (registry.Module, bool, error) {
	var offered []registry.Module
	for _, m := range mods {
		if m.ID == id && (version == "" || m.Version == version) {
			offered = append(offered, m)
		}
	}
	switch {
	case len(offered) == 0:
		return registry.Module{}, false, nil
	case version != "" || len(offered) == 1:
		return offered[0], true, nil
	}
	best := offered[0]
	for _, m := range offered[1:] {
		c, err := selfupdate.CompareVersions(m.Version, best.Version)
		if err != nil {
			return registry.Module{}, false, fmt.Errorf("%s offers several versions that cannot be ordered (%s, %s); choose one with --version", id, best.Version, m.Version)
		}
		if c > 0 {
			best = m
		}
	}
	return best, true, nil
}

// checkTarget refuses to touch a folder that does not belong to this registry
// and applies the downgrade rule. A missing folder is fine.
func checkTarget(target string, c candidate, allowDowngrade bool) error {
	st, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%s exists and is not a folder; refusing to replace it", target)
	}
	data, err := os.ReadFile(filepath.Join(target, module.RegistryMetaFile))
	if err != nil {
		return fmt.Errorf("%s is a local module without %s; refusing to overwrite it", target, module.RegistryMetaFile)
	}
	meta, err := module.ParseRegistryMeta(data)
	if err != nil {
		return fmt.Errorf("%s has an unusable record (%v); refusing to overwrite it", target, err)
	}
	if meta.RegistryURL != c.cfg.URL {
		return fmt.Errorf("%s was installed from %s, not from %s; refusing to replace it", target, meta.RegistryURL, c.cfg.URL)
	}
	if meta.Version == c.mod.Version {
		return nil // same version: repair
	}
	if cmp, cerr := selfupdate.CompareVersions(c.mod.Version, meta.Version); cerr == nil && cmp > 0 {
		return nil
	}
	if !allowDowngrade {
		return fmt.Errorf("%s %s is installed and %s is not newer (or cannot be compared); pass --allow-downgrade to install it anyway", c.mod.ID, meta.Version, c.mod.Version)
	}
	return nil
}

// loadExtracted reads the extracted files back from disk (the same files that
// are installed afterwards) and parses the manifest. It insists that the
// manifest names the requested id and version.
func loadExtracted(dir string, files []modarchive.File, c candidate) ([]previewFile, module.Manifest, error) {
	loaded := make([]previewFile, 0, len(files))
	var manifest []byte
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Name)))
		if err != nil {
			return nil, module.Manifest{}, err
		}
		if f.Name == "manifest.toml" {
			manifest = data
		}
		loaded = append(loaded, previewFile{Name: f.Name, Content: data, Executable: f.Executable})
	}
	if manifest == nil {
		return nil, module.Manifest{}, errors.New("archive has no manifest.toml")
	}
	mf, err := module.ParseManifest(manifest)
	if err != nil {
		return nil, module.Manifest{}, fmt.Errorf("manifest.toml: %w", err)
	}
	if err := module.ValidateManifest(mf); err != nil {
		return nil, module.Manifest{}, fmt.Errorf("manifest.toml: %w", err)
	}
	if mf.Module.ID != c.mod.ID {
		return nil, module.Manifest{}, fmt.Errorf("manifest declares id %q, the index offers %q", mf.Module.ID, c.mod.ID)
	}
	if mf.Module.Version != c.mod.Version {
		return nil, module.Manifest{}, fmt.Errorf("manifest declares version %q, the index offers %q", mf.Module.Version, c.mod.Version)
	}
	return loaded, mf, nil
}

// writeRegistryMeta writes .registry.toml into dir and checks that it parses.
func writeRegistryMeta(dir string, c candidate, files []previewFile, allowHooks bool) error {
	meta := module.RegistryMeta{
		RegistryURL:   c.cfg.URL,
		Version:       c.mod.Version,
		ArchiveSHA256: c.mod.SHA256,
		Decisions:     module.RegistryDecisions{AllowHooks: allowHooks},
	}
	for _, f := range files {
		sum := sha256.Sum256(f.Content)
		meta.Files = append(meta.Files, module.RegistryFile{
			Path: f.Name, SHA256: hex.EncodeToString(sum[:]), Executable: f.Executable,
		})
	}
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(meta); err != nil {
		return fmt.Errorf("encode %s: %w", module.RegistryMetaFile, err)
	}
	if _, err := module.ParseRegistryMeta(buf.Bytes()); err != nil {
		return err
	}
	return writeFileTo(filepath.Join(dir, module.RegistryMetaFile), buf.Bytes())
}

func writeFileTo(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, bytes.NewReader(data)); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
