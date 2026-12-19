package pkgmgr_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/module"
	"github.com/JtheGunner/omnishell/internal/pkgmgr"
)

func TestInstallGitFallbackClonesWhenAbsent(t *testing.T) {
	vendor := t.TempDir()
	r := &pkgmgr.MockRunner{}
	fb := module.Fallback{
		Type: "git",
		Repo: "https://example.com/fzf.git",
		Dest: "{{.VendorDir}}/fzf",
		Run:  []string{"{{.VendorDir}}/fzf/install", "--bin"},
	}
	got, err := pkgmgr.InstallGitFallback(fb, pkgmgr.FallbackContext{VendorDir: vendor, Platform: "linux", Shell: "bash"}, r)
	if err != nil {
		t.Fatalf("InstallGitFallback: %v", err)
	}
	want := filepath.Join(vendor, "fzf")
	if got != want {
		t.Fatalf("vendorPath = %q, want %q", got, want)
	}
	if len(r.Calls) != 2 {
		t.Fatalf("calls = %v, want clone then run", r.Calls)
	}
	if r.Calls[0] != "git clone --depth 1 https://example.com/fzf.git "+want {
		t.Fatalf("clone call = %q", r.Calls[0])
	}
	if r.Calls[1] != filepath.Join(vendor, "fzf", "install")+" --bin" {
		t.Fatalf("run call = %q", r.Calls[1])
	}
}

func TestInstallGitFallbackHandlesSpacesInVendorDir(t *testing.T) {
	vendor := filepath.Join(t.TempDir(), "dir with spaces")
	if err := os.MkdirAll(vendor, 0o755); err != nil {
		t.Fatal(err)
	}
	r := &pkgmgr.MockRunner{}
	fb := module.Fallback{
		Type: "git",
		Repo: "https://example.com/fzf.git",
		Dest: "{{.VendorDir}}/fzf",
		Run:  []string{"{{.VendorDir}}/fzf/install", "--bin"},
	}
	if _, err := pkgmgr.InstallGitFallback(fb, pkgmgr.FallbackContext{VendorDir: vendor, Platform: "linux"}, r); err != nil {
		t.Fatalf("InstallGitFallback: %v", err)
	}
	// The run step must be a single argv element for the script path, not two
	// tokens split on the space in "dir with spaces".
	want := filepath.Join(vendor, "fzf", "install") + " --bin"
	if r.Calls[1] != want {
		t.Fatalf("run call = %q, want %q", r.Calls[1], want)
	}
}

func TestInstallGitFallbackSkipsWhenDestPopulated(t *testing.T) {
	vendor := t.TempDir()
	dest := filepath.Join(vendor, "fzf")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "bin"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := &pkgmgr.MockRunner{}
	fb := module.Fallback{Type: "git", Repo: "r", Dest: "{{.VendorDir}}/fzf"}
	got, err := pkgmgr.InstallGitFallback(fb, pkgmgr.FallbackContext{VendorDir: vendor}, r)
	if err != nil || got != dest {
		t.Fatalf("got %q err %v", got, err)
	}
	if len(r.Calls) != 0 {
		t.Fatalf("should not clone when dest populated; calls=%v", r.Calls)
	}
}

func TestInstallGitFallbackRejectsUnknownType(t *testing.T) {
	_, err := pkgmgr.InstallGitFallback(module.Fallback{Type: "tarball"}, pkgmgr.FallbackContext{VendorDir: t.TempDir()}, &pkgmgr.MockRunner{})
	if err == nil {
		t.Fatal("want error for unsupported fallback type")
	}
}

func TestInstallGitFallbackClonesPinnedRef(t *testing.T) {
	vendor := t.TempDir()
	r := &pkgmgr.MockRunner{}
	fb := module.Fallback{Type: "git", Repo: "https://example.com/fzf.git", Dest: "{{.VendorDir}}/fzf", Ref: "v1.2.3"}
	dest, err := pkgmgr.InstallGitFallback(fb, pkgmgr.FallbackContext{VendorDir: vendor}, r)
	if err != nil {
		t.Fatalf("InstallGitFallback: %v", err)
	}
	want := "git -c advice.detachedHead=false clone --depth 1 --branch v1.2.3 https://example.com/fzf.git " + dest
	if len(r.Calls) != 1 || r.Calls[0] != want {
		t.Fatalf("clone calls = %v, want [%q]", r.Calls, want)
	}
}

func populatedClone(t *testing.T) (vendor, dest string) {
	t.Helper()
	vendor = t.TempDir()
	dest = filepath.Join(vendor, "fzf")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dest, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return vendor, dest
}

func updateFallbackSpec() module.Fallback {
	return module.Fallback{
		Type: "git", Repo: "https://example.com/fzf.git", Dest: "{{.VendorDir}}/fzf", Ref: "v2",
		Run: []string{"{{.VendorDir}}/fzf/install", "--bin"},
	}
}

func TestUpdateGitFallbackFetchesChecksOutAndRebuilds(t *testing.T) {
	vendor, dest := populatedClone(t)
	r := &pkgmgr.MockRunner{}
	got, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, r)
	if err != nil || got != dest {
		t.Fatalf("UpdateGitFallback = %q, %v; want %q, nil", got, err, dest)
	}
	want := []string{
		"git -C " + dest + " status --porcelain --untracked-files=no",
		"git -C " + dest + " fetch --depth 1 https://example.com/fzf.git refs/tags/v2",
		"git -C " + dest + " -c advice.detachedHead=false checkout --detach FETCH_HEAD",
		filepath.Join(dest, "install") + " --bin",
	}
	if strings.Join(r.Calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(r.Calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestUpdateGitFallbackLeavesAModifiedCloneAlone(t *testing.T) {
	vendor, dest := populatedClone(t)
	status := "git -C " + dest + " status --porcelain --untracked-files=no"
	r := &pkgmgr.MockRunner{Responses: map[string]pkgmgr.MockResponse{status: {Out: []byte(" M install\n")}}}
	got, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, r)
	if !errors.Is(err, pkgmgr.ErrCloneModified) || got != dest {
		t.Fatalf("UpdateGitFallback = %q, %v; want %q, ErrCloneModified", got, err, dest)
	}
	if len(r.Calls) != 1 {
		t.Fatalf("a modified clone must not be fetched or rebuilt; calls = %v", r.Calls)
	}
}

func TestUpdateGitFallbackFetchFailureStopsBeforeTheBuild(t *testing.T) {
	vendor, dest := populatedClone(t)
	fetch := "git -C " + dest + " fetch --depth 1 https://example.com/fzf.git refs/tags/v2"
	r := &pkgmgr.MockRunner{Responses: map[string]pkgmgr.MockResponse{fetch: {Err: errors.New("network down")}}}
	if _, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, r); err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("err = %v, want the fetch error", err)
	}
	for _, c := range r.Calls {
		if strings.Contains(c, "install --bin") {
			t.Fatalf("the build must not run after a failed fetch: %v", r.Calls)
		}
	}
}

func TestUpdateGitFallbackKeepsTheCloneWhenTheBuildFails(t *testing.T) {
	vendor, dest := populatedClone(t)
	build := filepath.Join(dest, "install") + " --bin"
	r := &pkgmgr.MockRunner{Responses: map[string]pkgmgr.MockResponse{build: {Err: errors.New("build failed")}}}
	if _, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, r); err == nil {
		t.Fatal("want the build error")
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatalf("a failed update must not delete the existing clone: %v", err)
	}
}

func TestUpdateGitFallbackRejectsBadInput(t *testing.T) {
	emptyVendor := t.TempDir() // no clone inside
	if _, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: emptyVendor}, &pkgmgr.MockRunner{}); err == nil {
		t.Fatal("want an error for a missing clone")
	}
	vendor, _ := populatedClone(t)
	fb := updateFallbackSpec()
	fb.Ref = ""
	if _, err := pkgmgr.UpdateGitFallback(fb, pkgmgr.FallbackContext{VendorDir: vendor}, &pkgmgr.MockRunner{}); err == nil {
		t.Fatal("want an error without a ref")
	}
}

func TestUpdateGitFallbackNeverRunsGitInADirectoryThatIsNotAClone(t *testing.T) {
	vendor := t.TempDir()
	dest := filepath.Join(vendor, "fzf")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &pkgmgr.MockRunner{}
	got, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, r)
	if !errors.Is(err, pkgmgr.ErrNotAClone) || got != dest {
		t.Fatalf("UpdateGitFallback = %q, %v; want %q, ErrNotAClone", got, err, dest)
	}
	if len(r.Calls) != 0 {
		t.Fatalf("git must not run in a directory that is not a clone (it could reach an enclosing repository): %v", r.Calls)
	}
}

const missingRefStderr = "fatal: couldn't find remote ref refs/tags/v2"

func fetchCalls(dest, ref string) []string {
	return []string{
		"git -C " + dest + " status --porcelain --untracked-files=no",
		"git -C " + dest + " fetch --depth 1 https://example.com/fzf.git " + ref,
	}
}

func TestUpdateGitFallbackFallsBackToABranchWhenNoTagMatches(t *testing.T) {
	vendor, dest := populatedClone(t)
	tag := "git -C " + dest + " fetch --depth 1 https://example.com/fzf.git refs/tags/v2"
	r := &pkgmgr.MockRunner{Responses: map[string]pkgmgr.MockResponse{tag: {Err: errors.New("exit status 128"), Stderr: missingRefStderr}}}
	if _, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, r); err != nil {
		t.Fatalf("UpdateGitFallback: %v", err)
	}
	want := []string{
		"git -C " + dest + " status --porcelain --untracked-files=no",
		tag,
		"git -C " + dest + " fetch --depth 1 https://example.com/fzf.git refs/heads/v2",
		"git -C " + dest + " -c advice.detachedHead=false checkout --detach FETCH_HEAD",
		filepath.Join(dest, "install") + " --bin",
	}
	if strings.Join(r.Calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(r.Calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestUpdateGitFallbackNamesBothAttemptsWithoutRawStderrWhenTheRefResolvesNowhere(t *testing.T) {
	vendor, dest := populatedClone(t)
	base := "git -C " + dest + " fetch --depth 1 https://example.com/fzf.git "
	r := &pkgmgr.MockRunner{Responses: map[string]pkgmgr.MockResponse{
		base + "refs/tags/v2":  {Err: errors.New("tag exit 128"), Stderr: missingRefStderr + " https://user:secret@example.com"},
		base + "refs/heads/v2": {Err: errors.New("branch exit 128"), Stderr: "fatal: couldn't find remote ref refs/heads/v2"},
	}}
	_, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, r)
	if err == nil {
		t.Fatal("want an error")
	}
	for _, part := range []string{"v2", "refs/tags/v2", "refs/heads/v2", "tag exit 128", "branch exit 128"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q lacks %q", err, part)
		}
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "couldn't find") {
		t.Errorf("raw stderr leaked into the error: %v", err)
	}
	want := fetchCalls(dest, "refs/tags/v2")
	want = append(want, base+"refs/heads/v2")
	if strings.Join(r.Calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n%s\nwant:\n%s", strings.Join(r.Calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestUpdateGitFallbackDoesNotTryTheBranchAfterANonMissingTagError(t *testing.T) {
	vendor, dest := populatedClone(t)
	tag := "git -C " + dest + " fetch --depth 1 https://example.com/fzf.git refs/tags/v2"
	r := &pkgmgr.MockRunner{Responses: map[string]pkgmgr.MockResponse{tag: {Err: errors.New("exit status 128"), Stderr: "fatal: unable to access: timeout"}}}
	_, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, r)
	if err == nil || !strings.Contains(err.Error(), "refs/tags/v2") || !strings.Contains(err.Error(), "exit status 128") {
		t.Fatalf("err = %v, want the tag fetch error naming the ref", err)
	}
	if strings.Contains(err.Error(), "timeout") {
		t.Errorf("raw stderr leaked into the error: %v", err)
	}
	if got, want := strings.Join(r.Calls, "\n"), strings.Join(fetchCalls(dest, "refs/tags/v2"), "\n"); got != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", got, want)
	}
}

// plainRunner hides StderrRunner, like a Runner that cannot expose stderr.
type plainRunner struct{ m *pkgmgr.MockRunner }

func (p plainRunner) Run(name string, args ...string) ([]byte, error) { return p.m.Run(name, args...) }
func (p plainRunner) Look(name string) (string, error)                { return p.m.Look(name) }

func TestUpdateGitFallbackWithoutStderrAccessNeverTriesTheBranch(t *testing.T) {
	vendor, dest := populatedClone(t)
	tag := "git -C " + dest + " fetch --depth 1 https://example.com/fzf.git refs/tags/v2"
	m := &pkgmgr.MockRunner{Responses: map[string]pkgmgr.MockResponse{tag: {Err: errors.New("exit status 128"), Stderr: missingRefStderr}}}
	if _, err := pkgmgr.UpdateGitFallback(updateFallbackSpec(), pkgmgr.FallbackContext{VendorDir: vendor}, plainRunner{m}); err == nil {
		t.Fatal("want an error")
	}
	if got, want := strings.Join(m.Calls, "\n"), strings.Join(fetchCalls(dest, "refs/tags/v2"), "\n"); got != want {
		t.Fatalf("calls:\n%s\nwant:\n%s", got, want)
	}
}

func TestExecRunnerRunCapturingStderr(t *testing.T) {
	var forwarded strings.Builder
	r := pkgmgr.ExecRunner{Stdout: &forwarded, Stderr: &forwarded}

	out, stderr, err := r.RunCapturingStderr("sh", "-c", `echo "fatal: couldn't find remote ref x" >&2; echo out; exit 1`)
	if err == nil {
		t.Fatal("want the exit error")
	}
	if strings.TrimSpace(string(out)) != "out" || !strings.Contains(stderr, "couldn't find remote ref") {
		t.Fatalf("out = %q, stderr = %q", out, stderr)
	}
	if forwarded.Len() != 0 {
		t.Fatalf("nothing may be forwarded, got %q", forwarded.String())
	}
	if strings.Contains(err.Error(), "couldn't find") {
		t.Fatalf("stderr must not be part of the error: %v", err)
	}

	_, stderr, err = r.RunCapturingStderr("sh", "-c", `i=0; while [ $i -lt 2000 ]; do echo xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx >&2; i=$((i+1)); done`)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(stderr) == 0 || len(stderr) > 4096 {
		t.Fatalf("stderr length = %d, want 1..4096", len(stderr))
	}

	_, stderr, err = r.RunCapturingStderr("sh", "-c", `echo "$LC_ALL" >&2`)
	if err != nil || stderr != "C" {
		t.Fatalf("LC_ALL = %q, err = %v, want C", stderr, err)
	}
}
