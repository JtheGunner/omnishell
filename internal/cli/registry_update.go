package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/JtheGunner/omnishell/internal/config"
	"github.com/JtheGunner/omnishell/internal/engine"
	"github.com/JtheGunner/omnishell/internal/modarchive"
	"github.com/JtheGunner/omnishell/internal/module"
	"github.com/JtheGunner/omnishell/internal/registry"
	"github.com/JtheGunner/omnishell/internal/selfupdate"
)

type registryUpdateOptions struct {
	id           string
	registryName string
	allowHooks   bool
	yes          bool
	discardLocal bool
}

func newRegistryUpdateCmd() *cobra.Command {
	var o registryUpdateOptions
	cmd := &cobra.Command{
		Use:   "update <id>",
		Short: "Update a registry module to a newer version after showing what changes",
		Long: `Look up a newer version of a module that was installed with 'registry install'
in the registry it came from, and show what would change: packages, fallbacks,
hooks and a diff of every file against the installed version, with control
characters, invisible Unicode and invalid UTF-8 shown as escapes. After you
confirm, the module folder is replaced.

Only a folder with a matching .registry.toml is replaced, and only by a
strictly newer version of the same registry. Without a newer version nothing
happens. Going back is 'registry install <id> --version <v> --allow-downgrade'.
'omnishell apply' never updates a module and never uses the network for it.

The stored hook approval is kept. If the new version brings hooks or fallbacks
that the installed one did not have, you are asked a second question for them;
with --yes (which never grants it) the module is updated with hooks and
fallbacks switched off. Changed content of an already approved hook is shown in
the diff and covered by the normal confirmation: the approval is a speed bump,
not a sandbox.

If files of the module folder differ from the install record, the command lists
them and stops, unless --discard-local-changes is given. --yes never enables
that. Without --yes the command needs a terminal.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.id = args[0]
			if err := updateFromRegistry(cmd, o); err != nil {
				return escapedError{err}
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&o.registryName, "registry", "", "registry name or URL; must be the registry the module was installed from")
	f.BoolVar(&o.allowHooks, "allow-hooks", false, "approve the module's hooks and fallbacks, including new ones (no sandbox)")
	f.BoolVarP(&o.yes, "yes", "y", false, "skip the update confirmation (the preview is still printed)")
	f.BoolVar(&o.discardLocal, "discard-local-changes", false, "replace the folder even if its files differ from the install record")
	return cmd
}

// installedModule is a registry module as recorded on disk.
type installedModule struct {
	dir  string
	meta module.RegistryMeta
}

// readInstalled loads the install record of the module folder dir. A missing
// folder, a folder that is not a directory and a folder without a usable
// record are refused: only a folder with a record is ever replaced.
func readInstalled(id, dir string) (installedModule, error) {
	st, err := os.Lstat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return installedModule{}, fmt.Errorf("%s is not installed; install it with omnishell registry install %s", id, id)
	case err != nil:
		return installedModule{}, err
	case !st.IsDir():
		return installedModule{}, fmt.Errorf("%s exists and is not a folder; refusing to replace it", dir)
	}
	data, err := os.ReadFile(filepath.Join(dir, module.RegistryMetaFile))
	if err != nil {
		return installedModule{}, fmt.Errorf("%s is a local module without %s; refusing to replace it", dir, module.RegistryMetaFile)
	}
	meta, err := module.ParseRegistryMeta(data)
	if err != nil {
		return installedModule{}, fmt.Errorf("%s has an unusable record (%v); refusing to replace it", dir, err)
	}
	return installedModule{dir: dir, meta: meta}, nil
}

// newerPicker returns the pick function for selectCandidateWith: the highest
// version that is strictly newer than installed. Versions that cannot be
// compared with it are never picked; the counters tell the caller why nothing
// was picked.
type newerPicker struct {
	id, installed string
	offered       int
	uncomparable  int
}

func (p *newerPicker) pick(mods []registry.Module) (registry.Module, bool, error) {
	var best registry.Module
	found := false
	for _, m := range mods {
		if m.ID != p.id {
			continue
		}
		p.offered++
		c, err := selfupdate.CompareVersions(m.Version, p.installed)
		if err != nil {
			p.uncomparable++
			continue
		}
		if c <= 0 {
			continue
		}
		if !found {
			best, found = m, true
			continue
		}
		cmp, err := selfupdate.CompareVersions(m.Version, best.Version)
		if err != nil {
			return registry.Module{}, false, fmt.Errorf("%s offers several newer versions that cannot be ordered (%s, %s)", p.id, best.Version, m.Version)
		}
		if cmp > 0 {
			best = m
		}
	}
	return best, found, nil
}

func updateFromRegistry(cmd *cobra.Command, o registryUpdateOptions) error {
	out := cmd.OutOrStdout()
	errOut := cmd.ErrOrStderr()
	deps := registryDeps

	if !module.ValidID(o.id) {
		return fmt.Errorf("%q is not a valid module id", o.id)
	}
	// Before any network access, like install.
	if !o.yes && !deps.stdinIsTerminal() {
		return errors.New("no terminal to ask for confirmation: run it in a terminal or pass --yes (which never grants new hooks or fallbacks and never enables --discard-local-changes)")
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

	configDir := e.Platform.ConfigDir
	inst, err := readInstalled(o.id, filepath.Join(configDir, "modules", o.id))
	if err != nil {
		return err
	}

	// The source never changes: only registries at the recorded URL are asked.
	sameSource := config.Config{Registries: map[string]config.RegistryConfig{}}
	for name, rc := range cfg.Registries {
		if rc.URL == inst.meta.RegistryURL {
			sameSource.Registries[name] = rc
		}
	}
	if len(sameSource.Registries) == 0 {
		return fmt.Errorf("%s was installed from %s, which is not in [registries] any more; add it again to update", o.id, inst.meta.RegistryURL)
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	picker := &newerPicker{id: o.id, installed: inst.meta.Version}
	c, err := selectCandidateWith(ctx, deps, sameSource, o.registryName, o.id, filepath.Join(configDir, registry.StateFileName), picker.pick)
	var none noCandidateError
	if errors.As(err, &none) {
		switch {
		case picker.offered == 0:
			return fmt.Errorf("the registry no longer offers %s", o.id)
		case picker.uncomparable > 0:
			return fmt.Errorf("the registry offers versions of %s that cannot be compared with the installed %s, so none is installed; to move to one deliberately use omnishell registry install %s --version <v> --allow-downgrade", o.id, inst.meta.Version, o.id)
		}
		_, _ = fmt.Fprintf(out, "%s %s is up to date.\n", escapeInline(o.id), escapeInline(inst.meta.Version))
		return nil
	}
	if err != nil {
		return err
	}
	if err := checkTarget(inst.dir, c, false); err != nil {
		return err
	}

	changes := module.RegistryFolderChanges(os.DirFS(inst.dir), inst.meta)
	if len(changes) > 0 {
		if !o.discardLocal {
			return fmt.Errorf("%s differs from its install record: %s; nothing was changed. Review or save your edits, then pass --discard-local-changes to replace the folder", o.id, strings.Join(changes, "; "))
		}
		previewWriter{out}.wrapped("WARNING: ", "local changes in the module folder are discarded: "+escapeInline(strings.Join(changes, "; ")))
	}

	archivePath, err := modarchive.Fetch(deps.Downloader, c.cfg.URL, c.mod.ArchiveURL, c.mod.SHA256, inst.dir)
	if err != nil {
		return fmt.Errorf("fetch %s %s from %s: %w", c.mod.ID, c.mod.Version, c.name, err)
	}
	defer func() { _ = os.Remove(archivePath) }()

	tmpDir, err := modarchive.NewTempDir(inst.dir)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	files, err := modarchive.Extract(archivePath, tmpDir)
	if err != nil {
		return fmt.Errorf("unpack %s %s: %w", c.mod.ID, c.mod.Version, err)
	}
	loaded, mf, err := loadExtracted(tmpDir, files, c)
	if err != nil {
		return err
	}

	old := loadInstalledFiles(inst)
	newHooks, newFallbacks := addedHooksAndFallbacks(inst.meta, old, loaded, mf)
	hasNew := len(newHooks) > 0 || len(newFallbacks) > 0

	allow, verdict := o.allowHooks, ""
	needsSecondQuestion := false
	switch {
	case o.allowHooks:
	case !inst.meta.Decisions.AllowHooks:
		verdict = "will NOT run (not approved when installed; pass --allow-hooks to approve)"
	case !hasNew:
		allow, verdict = true, "WILL RUN on apply (approved when installed; no new hooks or fallbacks)"
	case o.yes:
		verdict = "will NOT run (the new hooks or fallbacks need your approval; --yes never grants it)"
	default:
		needsSecondQuestion = true
		verdict = "will NOT run unless you approve the new ones in the second question below"
	}

	printSummary(out, installPreview{
		RegistryName: c.name,
		RegistryURL:  c.cfg.URL,
		Version:      c.mod.Version,
		ArchiveSHA:   c.mod.SHA256,
		Manifest:     mf,
		Files:        loaded,
		AllowHooks:   o.allowHooks,
		Verdict:      verdict,
	})
	printAdded(previewWriter{out}, newHooks, newFallbacks)
	printChanges(previewWriter{out}, inst, old, loaded)

	question := fmt.Sprintf("Update %s from %s to %s (%s)?", escapeInline(o.id), escapeInline(inst.meta.Version), escapeInline(c.mod.Version), escapeInline(c.name))
	if !o.yes && !promptFn(question) {
		return engine.ErrAborted
	}
	if needsSecondQuestion {
		allow = promptFn("The new version adds hooks or fallbacks that were not approved before (listed above). Let hooks and fallbacks run? This is no sandbox")
	}
	// The stored approval is lost only when the new version needs a new one and
	// it was not given.
	downgraded := inst.meta.Decisions.AllowHooks && hasNew && !allow

	if err := writeRegistryMeta(tmpDir, c, loaded, allow); err != nil {
		return err
	}
	if err := modarchive.Install(tmpDir, inst.dir); err != nil {
		return fmt.Errorf("update %s: %w", o.id, err)
	}
	_, _ = fmt.Fprintf(out, "Updated %s from %s to %s in %s\n", escapeInline(o.id), escapeInline(inst.meta.Version), escapeInline(c.mod.Version), escapeInline(inst.dir))
	if downgraded {
		_, _ = fmt.Fprintf(out, "Its hooks and fallbacks were approved before, but the new version adds ones you have not approved, so they are switched off (allow_hooks = false). To approve them: omnishell registry install %s --version %s --allow-hooks\n",
			escapeInline(o.id), escapeInline(c.mod.Version))
	}
	return nil
}

// installedFiles holds what is known about the installed version's files: the
// content of every file that still matches the record. A file that was changed
// or deleted locally has no entry, because the record keeps only hashes.
type installedFiles map[string][]byte

func loadInstalledFiles(inst installedModule) installedFiles {
	files := installedFiles{}
	for _, rf := range inst.meta.Files {
		data, err := os.ReadFile(filepath.Join(inst.dir, filepath.FromSlash(rf.Path)))
		if err != nil {
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) == rf.SHA256 {
			files[rf.Path] = data
		}
	}
	return files
}

// fallbackKey identifies a fallback across versions by everything that
// influences what it executes or downloads: type, repo, dest, bin, the full run
// argv, requires, replaces and every asset (os, arch, goarm, the un-rendered URL
// template and member). Only the pin may change without a new approval: ref and
// the asset sha256 values. The encoding is JSON, so field and element
// boundaries are unambiguous.
func fallbackKey(fb module.Fallback) string {
	fb.Type = orDefault(fb.Type, "git")
	fb.Ref = ""
	fb.Assets = append([]module.Asset(nil), fb.Assets...)
	for i := range fb.Assets {
		fb.Assets[i].SHA256 = ""
	}
	key, err := json.Marshal(fb)
	if err != nil { // plain strings and slices cannot fail; never match on error
		return "unencodable:" + fmt.Sprint(fb)
	}
	return string(key)
}

// addedHooksAndFallbacks lists the hook files and fallbacks of the new version
// that the installed one did not have. A hook is new by file name (the record
// lists every installed file); a fallback is new by fallbackKey. When the
// installed manifest cannot be read back intact, every new fallback counts as
// new.
func addedHooksAndFallbacks(meta module.RegistryMeta, old installedFiles, files []previewFile, mf module.Manifest) (hooks []string, fallbacks []module.Fallback) {
	had := map[string]bool{}
	for _, f := range meta.Files {
		had[f.Path] = true
	}
	for _, f := range files {
		if strings.HasPrefix(f.Name, "hooks/") && !had[f.Name] {
			hooks = append(hooks, f.Name)
		}
	}
	sort.Strings(hooks)

	hadFallback := map[string]bool{}
	if data, ok := old["manifest.toml"]; ok {
		if oldMf, err := module.ParseManifest(data); err == nil {
			for _, fb := range oldMf.Packages.Fallback {
				hadFallback[fallbackKey(fb)] = true
			}
		}
	}
	for _, fb := range mf.Packages.Fallback {
		// An invalid ref (the manifest check rejects it too) could steer a path
		// while the key ignores refs, so such a fallback is never "known".
		if !module.ValidFallbackRef(fb.Ref) || !hadFallback[fallbackKey(fb)] {
			fallbacks = append(fallbacks, fb)
		}
	}
	return hooks, fallbacks
}

// printAdded lists the hooks and fallbacks that need a new approval.
func printAdded(out previewWriter, hooks []string, fallbacks []module.Fallback) {
	if len(hooks) == 0 && len(fallbacks) == 0 {
		return
	}
	out.raw("\nNEW since the installed version (not covered by an earlier approval):\n")
	for _, h := range hooks {
		out.wrapped("  hook      ", escapeInline(h))
	}
	for _, fb := range fallbacks {
		out.wrapped("  fallback  ", "type="+escapeInline(orDefault(fb.Type, "git")))
		printField(out, "repo", fb.Repo)
		printField(out, "ref", fb.Ref)
		printField(out, "dest", fb.Dest)
		printField(out, "bin", fb.Bin)
		printField(out, "run", strings.Join(fb.Run, " "))
	}
}

// printChanges prints, per file, how the new version differs from the
// installed one as the record describes it.
func printChanges(out previewWriter, inst installedModule, old installedFiles, files []previewFile) {
	out.raw("\n")
	out.wrapped("Changes against the installed version ", escapeInline(inst.meta.Version)+":")
	recorded := map[string]module.RegistryFile{}
	for _, rf := range inst.meta.Files {
		recorded[rf.Path] = rf
	}
	sorted := append([]previewFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	inNew := map[string]bool{}
	for _, f := range sorted {
		inNew[f.Name] = true
		name := escapeInline(f.Name)
		oldData, haveOld := old[f.Name]
		rec, wasInstalled := recorded[f.Name]
		switch {
		case !wasInstalled:
			out.raw("\n")
			out.wrapped("===== ", name+" (new file) =====")
			printFileBody(out, f)
		case !haveOld:
			out.raw("\n")
			out.wrapped("===== ", name+" (installed content unknown: the local copy differs from the record; shown in full) =====")
			printFileBody(out, f)
		case string(oldData) == string(f.Content) && rec.Executable == f.Executable:
			out.wrapped("  unchanged: ", name)
		default:
			out.raw("\n")
			header := name + " (changed"
			if rec.Executable != f.Executable {
				header += fmt.Sprintf("; executable %t -> %t", rec.Executable, f.Executable)
			}
			out.wrapped("===== ", header+") =====")
			text, count := Escape(string(f.Content))
			printFileWarnings(out, name, text, splitLines(text), count)
			printDiff(out, name, oldData, f.Content)
		}
	}
	var removed []string
	for p := range recorded {
		if !inNew[p] {
			removed = append(removed, p)
		}
	}
	sort.Strings(removed)
	for _, p := range removed {
		out.wrapped("  removed: ", escapeInline(p))
	}
	out.raw("\n")
}
