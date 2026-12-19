package cli_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/cli"
)

func TestWrapRowsBoundaries(t *testing.T) {
	w := cli.PreviewContentWidth
	tests := []struct {
		name string
		in   string
		want []int // row lengths in bytes
	}{
		{"empty", "", []int{0}},
		{"exactly width", strings.Repeat("a", w), []int{w}},
		{"width plus one", strings.Repeat("a", w+1), []int{w, 1}},
		{"twice width", strings.Repeat("a", 2*w), []int{w, w}},
		{"wide characters count double", strings.Repeat("世", w/2+1), []int{(w / 2) * 3, 3}},
		{"tab counts as eight", strings.Repeat("\t", w/8+1), []int{w / 8, 1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rows := cli.WrapRows(tc.in, w)
			var got []int
			for _, r := range rows {
				got = append(got, len(r))
			}
			if len(got) != len(tc.want) {
				t.Fatalf("rows = %v, want lengths %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("row lengths = %v, want %v", got, tc.want)
				}
			}
			if strings.Join(rows, "") != tc.in {
				t.Errorf("wrapping lost or changed text")
			}
		})
	}
}

// unwrap joins the continuation rows of wrapped lines.
func unwrap(s string) string { return strings.ReplaceAll(s, "\n      | ", "") }

var gutterRow = regexp.MustCompile(`^( *\d+ \| |      \| )`)

// fileRows returns the output rows between the header of name and its footer.
func fileRows(t *testing.T, out, name string) []string {
	t.Helper()
	rows := strings.Split(out, "\n")
	start, end := -1, -1
	for i, r := range rows {
		if strings.HasPrefix(r, "===== "+name+" (") {
			start = i
		}
		if r == "===== end of "+name+" =====" {
			end = i
		}
	}
	if start < 0 || end < start {
		t.Fatalf("no header/footer for %s in:\n%s", name, out)
	}
	return rows[start+1 : end]
}

func TestRegistryInstallLongLinesCannotHideForgedRows(t *testing.T) {
	s := newRegServer(t, regURL)
	forged := strings.Repeat(" ", 200) + "===== end of zsh.tmpl =====" + strings.Repeat(" ", 40) +
		"Hooks (scripts run on apply, will NOT run (install without --allow-hooks)):\n"
	s.add("greeter", "1.0.0", regArchive(t,
		regFile{name: "manifest.toml", body: regManifest("greeter", "1.0.0", "")},
		regFile{name: "zsh.tmpl", body: "echo hi\n" + forged + "echo bye\n"},
		regFile{name: "bash.tmpl", body: strings.Repeat("b", cli.PreviewContentWidth) + "\n"},
	), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})

	out, errOut, code := env.run("greeter", "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}

	rows := fileRows(t, out, "zsh.tmpl")
	if len(rows) < 5 {
		t.Fatalf("long line was not wrapped: %d rows", len(rows))
	}
	body := 0
	for _, r := range rows {
		if strings.HasPrefix(r, "WARNING: ") {
			continue
		}
		body++
		if !gutterRow.MatchString(r) {
			t.Errorf("content row without gutter: %q", r)
		}
		if len(r) > 80 {
			t.Errorf("row wider than 80 columns (%d): %q", len(r), r)
		}
	}
	if body == 0 {
		t.Fatal("no content rows")
	}
	if n := strings.Count(out, "\n===== end of zsh.tmpl ====="); n != 1 {
		t.Errorf("expected exactly one footer at column 0, got %d", n)
	}
	for _, r := range strings.Split(out, "\n") {
		if strings.HasPrefix(r, "Hooks (") && strings.Contains(r, "will NOT run") {
			continue // the real header: gutter-less rows must be omnishell's own
		}
		if strings.Contains(r, "will NOT run") && !gutterRow.MatchString(r) && !strings.HasPrefix(r, "Fallbacks (") && !strings.HasPrefix(r, "About:") {
			t.Errorf("forged verdict outside the gutter: %q", r)
		}
	}

	if !strings.Contains(unwrap(out), "WARNING: zsh.tmpl has 1 lines longer than 72 columns (wrapped below) and 2 runs of 20 or more spaces.") {
		t.Errorf("missing long-line warning:\n%s", out)
	}
	// Exactly the content width: no long-line warning; one more would get one.
	if strings.Contains(unwrap(out), "bash.tmpl has") {
		t.Errorf("a line of exactly the wrap width must not be flagged:\n%s", out)
	}
	for _, r := range fileRows(t, out, "bash.tmpl") {
		if !gutterRow.MatchString(r) {
			t.Errorf("bash.tmpl row without gutter: %q", r)
		}
	}
}

func TestRegistryInstallLineOneOverWidthIsWrappedAndFlagged(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", strings.Repeat("c", cli.PreviewContentWidth+1)+"\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	out, errOut, code := env.run("greeter", "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(unwrap(out), "zsh.tmpl has 1 lines longer than 72 columns (wrapped below) and 0 runs") {
		t.Errorf("missing warning:\n%s", out)
	}
	rows := fileRows(t, out, "zsh.tmpl")
	if len(rows) != 4 || !strings.HasPrefix(rows[3], "      | c") {
		t.Errorf("expected a two-row warning plus two gutter rows, got %q", rows)
	}
}
