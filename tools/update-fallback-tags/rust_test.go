package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cargoRepo = "https://github.com/o/tool.git"

// writeCargoModule writes a module at v1.2.3 that builds the crate in subdir
// and requires cargo 1.85.
func writeCargoModule(t *testing.T, subdir string) (dir, manifest string) {
	t.Helper()
	dir = t.TempDir()
	manifest = writeModule(t, dir, "tool", cargoRepo, "v1.2.3")
	raw, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	build := fmt.Sprintf("run  = [\"cargo\", \"install\", \"--path\", \"{{.VendorDir}}/tool%s\", \"--root\", \"{{.VendorDir}}\"]\nrequires = [\"cargo>=1.85\", \"cmake\"] # toolchain\n", subdir)
	if err := os.WriteFile(manifest, append(raw, build...), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, manifest
}

func TestUpdateChecksTheRustVersion(t *testing.T) {
	cases := []struct {
		name     string
		subdir   string
		files    map[string]string
		want     RustCheck
		requires string
	}{
		{
			name:     "too low is raised",
			files:    map[string]string{"Cargo.toml": "[package]\nrust-version = \"1.97\"\n"},
			want:     RustCheck{Declared: "1.85", Needed: "1.97", Raised: true},
			requires: "1.97",
		},
		{
			name:     "a patch release counts",
			files:    map[string]string{"Cargo.toml": "[package]\nrust-version = \"1.85.1\"\n"},
			want:     RustCheck{Declared: "1.85", Needed: "1.85.1", Raised: true},
			requires: "1.85.1",
		},
		{
			name:     "equal stays",
			files:    map[string]string{"Cargo.toml": "[package]\nrust-version = \"1.85.0\"\n"},
			want:     RustCheck{Declared: "1.85", Needed: "1.85"},
			requires: "1.85",
		},
		{
			name:     "lower is not lowered",
			files:    map[string]string{"Cargo.toml": "[package]\nrust-version = \"1.70\"\n"},
			want:     RustCheck{Declared: "1.85", Needed: "1.70"},
			requires: "1.85",
		},
		{
			name:   "inherited from the workspace",
			subdir: "/crates/tool",
			files: map[string]string{
				"crates/tool/Cargo.toml": "[package]\nrust-version.workspace = true\n",
				"Cargo.toml":             "[workspace.package]\nrust-version = \"1.95.0\"\n",
			},
			want:     RustCheck{Declared: "1.85", Needed: "1.95", Raised: true},
			requires: "1.95",
		},
		{
			name:     "not declared",
			files:    map[string]string{"Cargo.toml": "[package]\nname = \"tool\"\n"},
			want:     RustCheck{Declared: "1.85", Unknown: "Cargo.toml declares no rust-version"},
			requires: "1.85",
		},
		{
			name:     "no package",
			files:    map[string]string{"Cargo.toml": "[workspace]\nmembers = [\"core\"]\n"},
			want:     RustCheck{Declared: "1.85", Unknown: "Cargo.toml has no [package]"},
			requires: "1.85",
		},
		{
			name:     "unusable version",
			files:    map[string]string{"Cargo.toml": "[package]\nrust-version = \"1.9\\\"x\"\n"},
			want:     RustCheck{Declared: "1.85", Unknown: `unusable rust-version "1.9\"x"`},
			requires: "1.85",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, manifest := writeCargoModule(t, tc.subdir)
			res, err := Update(dir, tagRunner{lsRemoteTags}, &fakeReleases{files: tc.files})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Failures) != 0 || len(res.Changes) != 1 || res.Changes[0].Rust != tc.want {
				t.Fatalf("result = %+v, want Rust %+v", res, tc.want)
			}
			got, _ := os.ReadFile(manifest)
			for _, want := range []string{`ref  = "v1.3.0"`, `requires = ["cargo>=` + tc.requires + `", "cmake"] # toolchain`} {
				if !strings.Contains(string(got), want) {
					t.Errorf("manifest lacks %q:\n%s", want, got)
				}
			}
			if auto := sameMajor(res.Changes); auto != (tc.want.Unknown == "") {
				t.Errorf("sameMajor = %v with Unknown %q", auto, tc.want.Unknown)
			}
		})
	}
}

// A crate that is not where the build looks for it cannot be built, so the
// module must keep its working tag.
func TestUpdateLeavesACargoModuleUnchangedWhenTheCrateCannotBeRead(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"missing": nil,
		"invalid": {"Cargo.toml": "not toml"},
	} {
		dir, manifest := writeCargoModule(t, "")
		before, _ := os.ReadFile(manifest)
		res, err := Update(dir, tagRunner{lsRemoteTags}, &fakeReleases{files: files})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Changes) != 0 || len(res.Failures) != 1 || !strings.Contains(res.Failures[0].Err.Error(), "Cargo.toml") {
			t.Errorf("%s: result = %+v, want one failure naming Cargo.toml", name, res)
		}
		if after, _ := os.ReadFile(manifest); string(after) != string(before) {
			t.Errorf("%s: manifest changed:\n%s", name, after)
		}
	}
}

func TestRunRaisesTheReadmeRow(t *testing.T) {
	dir, _ := writeCargoModule(t, "")
	readme := filepath.Join(t.TempDir(), "README.md")
	const table = "| 🦀 | `tool`  | `cargo` ≥ %s, `cmake` |\n| 🦀 | `other` | `cargo` ≥ 1.80 |\n"
	if err := os.WriteFile(readme, fmt.Appendf(nil, table, "1.85"), 0o644); err != nil {
		t.Fatal(err)
	}
	rel := &fakeReleases{files: map[string]string{"Cargo.toml": "[package]\nrust-version = \"1.97\"\n"}}
	if err := run([]string{"--dir", dir, "--readme", readme}, &bytes.Buffer{}, tagRunner{lsRemoteTags}, rel); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(readme); string(got) != fmt.Sprintf(table, "1.97") {
		t.Fatalf("README:\n%s", got)
	}
}

func TestRewriteReadmeFailsWithoutARow(t *testing.T) {
	changes := []Change{{Module: "tool", Rust: RustCheck{Declared: "1.85", Needed: "1.97", Raised: true}}}
	if _, err := rewriteReadme("no table", changes); err == nil {
		t.Fatal("want an error so the table cannot go stale")
	}
}

func TestSummaryListsRustVersions(t *testing.T) {
	got := summary(Result{Changes: []Change{
		{Module: "a", Rust: RustCheck{Declared: "1.85", Needed: "1.97", Raised: true}},
		{Module: "b", Rust: RustCheck{Declared: "1.85", Needed: "1.80"}},
		{Module: "c", Rust: RustCheck{Declared: "1.85", Unknown: "no rust-version"}},
		{Module: "d"},
	}})
	for _, want := range []string{
		"- `a`: needs 1.97, raised `requires` from `cargo>=1.85`.",
		"- `b`: needs 1.80, covered by `cargo>=1.85`.",
		"`c`: not determined (no rust-version).",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("summary lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "- `d`") {
		t.Errorf("a module without a cargo build must not be listed:\n%s", got)
	}
}

func TestGitHubReleasesReadsAFileAtATag(t *testing.T) {
	var uri, accept string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri, accept = r.URL.RequestURI(), r.Header.Get("Accept")
		_, _ = w.Write([]byte("[package]"))
	}))
	defer srv.Close()
	g := githubReleases{client: srv.Client(), apiBase: srv.URL}
	got, err := g.File(cargoRepo, "v1.2.3", "crates/tool/Cargo.toml")
	if err != nil || string(got) != "[package]" {
		t.Fatalf("File = %q, %v", got, err)
	}
	if uri != "/repos/o/tool/contents/crates/tool/Cargo.toml?ref=v1.2.3" || !strings.Contains(accept, "raw") {
		t.Fatalf("request uri=%q accept=%q", uri, accept)
	}
}
