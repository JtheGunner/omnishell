package cli

import (
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"github.com/rivo/uniseg"

	"github.com/JtheGunner/omnishell/internal/module"
)

const (
	// previewWidth is the fixed display width the preview wraps at, whatever
	// the real terminal width is. A row that a terminal wraps by itself would
	// start at column 0 and could hide a forged line there, so omnishell wraps
	// first, at a width that fits a classic 80 column terminal.
	previewWidth = 80
	// previewMinContent is the narrowest content column a wrapped line gets.
	previewMinContent = 20
	// previewContentWidth is the content width of a file line behind its gutter.
	previewContentWidth = previewWidth - len(gutterFirst)
	// tabWidth is what a tab counts as when measuring a row: the most it can
	// expand to, so the measured width never underestimates the real one.
	tabWidth = 8
	// longSpaceRun is the length of a run of spaces that gets flagged.
	longSpaceRun = 20

	gutterFirst = "    1 | " // width reference for the numbered gutter
	gutterCont  = "      | " // continuation rows: same width, no line number
)

var spaceRunRe = regexp.MustCompile(" {" + fmt.Sprint(longSpaceRun) + ",}")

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
	// Verdict replaces the default statement about whether hooks and fallbacks
	// run. `registry update` sets it, because its answer depends on the stored
	// approval. It is a fixed string of omnishell's own, never registry text.
	Verdict string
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

// previewWriter prints preview rows. Every row that carries text from the
// registry is hard-wrapped at previewWidth, and each continuation row starts
// with gutterCont, so no terminal wrap can produce a row that looks like one of
// omnishell's own.
type previewWriter struct{ w io.Writer }

func (p previewWriter) raw(format string, args ...any) {
	_, _ = fmt.Fprintf(p.w, format, args...)
}

// wrapped prints prefix followed by text, wrapped to previewWidth columns.
func (p previewWriter) wrapped(prefix, text string) {
	avail := previewWidth - displayWidth(prefix)
	if avail < previewMinContent {
		avail = previewMinContent
	}
	for i, row := range wrapRows(text, avail) {
		if i == 0 {
			p.raw("%s%s\n", prefix, row)
			continue
		}
		p.raw("%s%s\n", gutterCont, row)
	}
}

// clusterWidth is the display width of one grapheme cluster; a tab counts as
// its widest expansion.
func clusterWidth(cluster string) int {
	if cluster == "\t" {
		return tabWidth
	}
	return uniseg.StringWidth(cluster)
}

func displayWidth(s string) int {
	n := 0
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		n += clusterWidth(g.Str())
	}
	return n
}

// wrapRows splits s into rows of at most width display columns (a single
// cluster wider than width gets a row of its own). It always returns at least
// one row.
func wrapRows(s string, width int) []string {
	var (
		rows []string
		cur  strings.Builder
		col  int
	)
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		cluster := g.Str()
		w := clusterWidth(cluster)
		if col > 0 && col+w > width {
			rows = append(rows, cur.String())
			cur.Reset()
			col = 0
		}
		cur.WriteString(cluster)
		col += w
	}
	return append(rows, cur.String())
}

// printPreview writes the install preview. Every string that comes from the
// registry goes through Escape; template and hook files are printed in full,
// each line behind a numbered gutter.
func printPreview(w io.Writer, p installPreview) {
	printSummary(w, p)
	out := previewWriter{w}
	files := append([]previewFile(nil), p.Files...)
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	for _, f := range files {
		printFile(out, f)
	}
	out.raw("\n")
}

// printSummary writes everything of the preview except the file contents:
// module header, packages, fallbacks, hooks and the hooks warning.
func printSummary(w io.Writer, p installPreview) {
	out := previewWriter{w}
	esc := escapeInline
	m := p.Manifest

	out.wrapped("Module:    ", esc(m.Module.ID)+" "+esc(p.Version))
	if m.Module.Name != "" {
		out.wrapped("Name:      ", esc(m.Module.Name))
	}
	if m.Module.Description != "" {
		out.wrapped("About:     ", esc(m.Module.Description))
	}
	out.wrapped("Registry:  ", esc(p.RegistryName)+" ("+esc(p.RegistryURL)+")")
	out.wrapped("Archive:   ", "sha256 "+p.ArchiveSHA)

	out.raw("\nPackages (installed by your package manager when you apply):\n")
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
		out.wrapped(fmt.Sprintf("  %-7s ", mg.name), esc(strings.Join(mg.list, ", ")))
	}
	if !hasPackages {
		out.raw("  none\n")
	}

	hooks, fallbackCount := p.hooksAndFallbacks()
	verdict := "will NOT run (install without --allow-hooks)"
	if p.AllowHooks {
		verdict = "WILL RUN on apply (--allow-hooks)"
	}
	if p.Verdict != "" {
		verdict = p.Verdict
	}

	out.raw("\nFallbacks (clone or download and build code, %s):\n", verdict)
	if fallbackCount == 0 {
		out.raw("  none\n")
	}
	for i, fb := range m.Packages.Fallback {
		out.wrapped(fmt.Sprintf("  [%d] ", i+1), "type="+esc(orDefault(fb.Type, "git")))
		printField(out, "repo", fb.Repo)
		printField(out, "ref", fb.Ref)
		printField(out, "dest", fb.Dest)
		printField(out, "bin", fb.Bin)
		printField(out, "run", strings.Join(fb.Run, " "))
		printField(out, "requires", strings.Join(fb.Requires, ", "))
		printField(out, "replaces", strings.Join(fb.Replaces, ", "))
		for _, a := range fb.Assets {
			printField(out, "asset", fmt.Sprintf("%s/%s %s sha256 %s", a.OS, a.Arch, a.URL, a.SHA256))
		}
	}

	out.raw("\nHooks (scripts run on apply, %s):\n", verdict)
	if len(hooks) == 0 {
		out.raw("  none\n")
	}
	for _, h := range hooks {
		out.wrapped("  ", esc(h))
	}

	if p.AllowHooks && (len(hooks) > 0 || fallbackCount > 0) {
		out.raw("\nWARNING: --allow-hooks lets this module run the code above with your\n" +
			"privileges (and sudo, if a script asks for it). This is no sandbox: the\n" +
			"only protection is that you read it now.\n")
	}
}

// printFile prints one file's header, warnings, numbered content and footer.
func printFile(out previewWriter, f previewFile) {
	name := escapeInline(f.Name)
	mode := ""
	if f.Executable {
		mode = ", executable"
	}
	out.raw("\n")
	out.wrapped("===== ", fmt.Sprintf("%s (%d bytes%s) =====", name, len(f.Content), mode))
	printFileBody(out, f)
}

// printFileBody prints the warnings, numbered content and footer of f, after
// the caller printed the header.
func printFileBody(out previewWriter, f previewFile) {
	text, count := Escape(string(f.Content))
	name := escapeInline(f.Name)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	printFileWarnings(out, name, text, lines, count)
	// Every content row sits behind a gutter that content cannot forge, so a
	// line of the file can never pass for a header, footer or verdict, however
	// long it is.
	for i, line := range lines {
		for j, row := range wrapRows(line, previewContentWidth) {
			if j == 0 {
				out.raw("%5d | %s\n", i+1, row)
				continue
			}
			out.raw("%s%s\n", gutterCont, row)
		}
	}
	out.wrapped("===== ", "end of "+name+" =====")
}

// printFileWarnings reports hidden characters, over-long lines and long runs
// of spaces in an escaped file text. name is already escaped.
func printFileWarnings(out previewWriter, name, text string, lines []string, count int) {
	if count > 0 {
		out.wrapped("WARNING: ", fmt.Sprintf("%s contains %d control, invisible or invalid characters, shown as escapes below.", name, count))
	}
	long, runs := 0, len(spaceRunRe.FindAllString(text, -1))
	for _, line := range lines {
		if displayWidth(line) > previewContentWidth {
			long++
		}
	}
	if long > 0 || runs > 0 {
		out.wrapped("WARNING: ", fmt.Sprintf("%s has %d lines longer than %d columns (wrapped below) and %d runs of %d or more spaces.",
			name, long, previewContentWidth, runs, longSpaceRun))
	}
}

func printField(out previewWriter, name, value string) {
	if value == "" {
		return
	}
	out.wrapped(fmt.Sprintf("      %-9s ", name+":"), escapeInline(value))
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
