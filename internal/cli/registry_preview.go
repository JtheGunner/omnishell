package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/JtheGunner/omnishell/internal/module"
)

// previewFile is one extracted file as read from disk for the preview.
type previewFile struct {
	Name       string
	Content    []byte
	Executable bool
}

// installPreview is everything the install preview prints.
type installPreview struct {
	RegistryName string
	RegistryURL  string
	Version      string
	ArchiveSHA   string
	Manifest     module.Manifest
	Files        []previewFile
	AllowHooks   bool
}

// hooksAndFallbacks reports whether the module ships hook scripts or package
// fallbacks, the two things the hooks gate controls.
func (p installPreview) hooksAndFallbacks() (hooks []string, fallbacks int) {
	for _, f := range p.Files {
		if strings.HasPrefix(f.Name, "hooks/") {
			hooks = append(hooks, f.Name)
		}
	}
	return hooks, len(p.Manifest.Packages.Fallback)
}

// printPreview writes the install preview. Every string that comes from the
// registry goes through Escape; template and hook files are printed in full.
func printPreview(w io.Writer, p installPreview) {
	esc := escapeInline
	m := p.Manifest
	pf := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }

	pf("Module:    %s %s\n", esc(m.Module.ID), esc(p.Version))
	if m.Module.Name != "" {
		pf("Name:      %s\n", esc(m.Module.Name))
	}
	if m.Module.Description != "" {
		pf("About:     %s\n", esc(m.Module.Description))
	}
	pf("Registry:  %s (%s)\n", esc(p.RegistryName), esc(p.RegistryURL))
	pf("Archive:   sha256 %s\n", p.ArchiveSHA)

	pf("\nPackages (installed by your package manager when you apply):\n")
	managers := []struct {
		name string
		list []string
	}{
		{"brew", m.Packages.Brew}, {"apt", m.Packages.Apt}, {"dnf", m.Packages.Dnf},
		{"pacman", m.Packages.Pacman}, {"zypper", m.Packages.Zypper}, {"apk", m.Packages.Apk},
	}
	hasPackages := false
	for _, mg := range managers {
		if len(mg.list) == 0 {
			continue
		}
		hasPackages = true
		pf("  %-7s %s\n", mg.name, esc(strings.Join(mg.list, ", ")))
	}
	if !hasPackages {
		pf("  none\n")
	}

	hooks, fallbackCount := p.hooksAndFallbacks()
	verdict := "will NOT run (install without --allow-hooks)"
	if p.AllowHooks {
		verdict = "WILL RUN on apply (--allow-hooks)"
	}

	pf("\nFallbacks (clone or download and build code, %s):\n", verdict)
	if fallbackCount == 0 {
		pf("  none\n")
	}
	for i, fb := range m.Packages.Fallback {
		pf("  [%d] type=%s\n", i+1, esc(orDefault(fb.Type, "git")))
		printField(w, "repo", fb.Repo)
		printField(w, "ref", fb.Ref)
		printField(w, "dest", fb.Dest)
		printField(w, "bin", fb.Bin)
		printField(w, "run", strings.Join(fb.Run, " "))
		printField(w, "requires", strings.Join(fb.Requires, ", "))
		printField(w, "replaces", strings.Join(fb.Replaces, ", "))
		for _, a := range fb.Assets {
			printField(w, "asset", fmt.Sprintf("%s/%s %s sha256 %s", a.OS, a.Arch, a.URL, a.SHA256))
		}
	}

	pf("\nHooks (scripts run on apply, %s):\n", verdict)
	if len(hooks) == 0 {
		pf("  none\n")
	}
	for _, h := range hooks {
		pf("  %s\n", esc(h))
	}

	if p.AllowHooks && (len(hooks) > 0 || fallbackCount > 0) {
		pf("\nWARNING: --allow-hooks lets this module run the code above with your\n" +
			"privileges (and sudo, if a script asks for it). This is no sandbox: the\n" +
			"only protection is that you read it now.\n")
	}

	files := append([]previewFile(nil), p.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	for _, f := range files {
		text, count := Escape(string(f.Content))
		mode := ""
		if f.Executable {
			mode = ", executable"
		}
		pf("\n===== %s (%d bytes%s) =====\n", esc(f.Name), len(f.Content), mode)
		if count > 0 {
			pf("WARNING: %s contains %d control, invisible or invalid characters, shown as escapes below.\n", esc(f.Name), count)
		}
		// Every content line sits behind a gutter that content cannot forge, so
		// a line of the file can never pass for a header, footer or verdict.
		for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
			pf("%5d | %s\n", i+1, line)
		}
		pf("===== end of %s =====\n", esc(f.Name))
	}
	pf("\n")
}

func printField(w io.Writer, name, value string) {
	if value == "" {
		return
	}
	_, _ = fmt.Fprintf(w, "      %-9s %s\n", name+":", escapeInline(value))
}

// escapeInline escapes s for a single line of omnishell's own output: besides
// what Escape makes visible, newline and tab become \n and \t, so a string from
// a registry can never start a line of its own.
func escapeInline(s string) string {
	e, _ := Escape(s)
	return strings.NewReplacer("\n", "\\n", "\t", "\\t").Replace(e)
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
