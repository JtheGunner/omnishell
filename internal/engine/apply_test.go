package engine_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/omnishell/internal/backup"
	"github.com/JtheGunner/omnishell/internal/config"
	"github.com/JtheGunner/omnishell/internal/engine"
	"github.com/JtheGunner/omnishell/internal/lockfile"
	"github.com/JtheGunner/omnishell/internal/module"
	"github.com/JtheGunner/omnishell/internal/pkgmgr"
	"github.com/JtheGunner/omnishell/internal/platform"
)

func applyEngine(t *testing.T, home string, mgr *pkgmgr.MockManager, out *bytes.Buffer) engine.Engine {
	t.Helper()
	reg, err := module.LoadRegistry(nil, "testdata/modules")
	if err != nil {
		t.Fatal(err)
	}
	return engine.Engine{
		Platform: platform.Info{
			OS:        platform.Linux,
			HomeDir:   home,
			ConfigDir: filepath.Join(home, ".config", "omnishell"),
			Shells: []platform.ShellInfo{
				{Name: "zsh", RCPath: filepath.Join(home, ".zshrc"), Present: false},
				{Name: "bash", RCPath: filepath.Join(home, ".bashrc"), Present: true},
			},
		},
		Registry:  reg,
		Manager:   mgr,
		ManagerOK: true,
		Runner:    &pkgmgr.MockRunner{},
		Now:       func() time.Time { return time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC) },
		Stdout:    out,
		Stderr:    out,
		Prompt:    func(string) bool { return true },
	}
}

func writeConfig(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestApplyFreshInstallWritesInitAndRC(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	e := applyEngine(t, home, mgr, &out)

	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, `
[omnishell]
version = 1
shells = ["bash"]
[modules.completion]
enabled = true
[modules.fzf]
enabled = true
[modules.fzf.options]
ctrl_r = true
`)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if err != nil {
		t.Fatalf("Apply: %v\noutput:\n%s", err, out.String())
	}
	if !res.Changed {
		t.Fatal("res.Changed = false")
	}

	initBash := filepath.Join(home, ".config", "omnishell", "init.bash")
	body, err := os.ReadFile(initBash)
	if err != nil {
		t.Fatalf("init.bash not written: %v", err)
	}
	if !strings.Contains(string(body), "# >>> omnishell:completion") ||
		!strings.Contains(string(body), "source fzf-key-bindings.bash") {
		t.Fatalf("init.bash content wrong:\n%s", body)
	}

	rc, _ := os.ReadFile(filepath.Join(home, ".bashrc"))
	if !strings.Contains(string(rc), `[ -f "$HOME/.config/omnishell/init.bash" ] && source`) {
		t.Fatalf(".bashrc missing source block:\n%s", rc)
	}
	if len(mgr.InstallCalls) != 1 || mgr.InstallCalls[0][0] != "fzf" {
		t.Fatalf("fzf not installed: %+v", mgr.InstallCalls)
	}

	lock, exists, err := lockfile.Load(lockPath)
	if err != nil || !exists {
		t.Fatalf("lock: exists=%v err=%v", exists, err)
	}
	if lock.Modules["fzf"].Status != "ok" || lock.Modules["fzf"].OptionsHash == "" {
		t.Fatalf("lock fzf state wrong: %+v", lock.Modules["fzf"])
	}
	if !lock.Modules["fzf"].Packages[0].InstalledByOmnishell {
		t.Fatal("fzf package not marked installed_by_omnishell")
	}
}

func TestApplyIsIdempotent(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	e := applyEngine(t, home, mgr, &out)
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)

	if _, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatal(err)
	}
	info1, _ := os.Stat(filepath.Join(home, ".config", "omnishell", "init.bash"))

	res, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Changed {
		t.Fatal("second apply reported a change")
	}
	info2, _ := os.Stat(filepath.Join(home, ".config", "omnishell", "init.bash"))
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatal("init.bash was rewritten on a no-op apply")
	}
	backups, _ := os.ReadDir(filepath.Join(home, ".config", "omnishell", "backups"))
	if len(backups) != 1 {
		t.Fatalf("no-op apply created a backup; backups=%d", len(backups))
	}
}

func TestApplyRefreshRegeneratesDeletedInitFile(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	e := applyEngine(t, home, mgr, &out)
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)

	if _, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatal(err)
	}
	initFile := filepath.Join(home, ".config", "omnishell", "init.bash")
	if err := os.Remove(initFile); err != nil {
		t.Fatal(err)
	}

	// A plain re-apply is a no-op: config and lock are unchanged and the
	// missing-but-not-stale init file slips past the idempotency check.
	if _, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(initFile); !os.IsNotExist(err) {
		t.Fatalf("plain apply unexpectedly regenerated init.bash (err=%v)", err)
	}

	// Refresh forces the rewrite.
	if _, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true, Refresh: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(initFile); err != nil {
		t.Fatalf("Refresh did not regenerate init.bash: %v", err)
	}
}

// TestApplyStablyDegradedIsIdempotent covers the C2 regression: a module that
// is permanently degraded by the plan (fzf needs a package, no package manager
// exists) must not make apply rewrite init.<shell> or cut a new backup on every
// run, and doctor must settle on module-degraded alone — no initfile-stale, no
// pending-apply.
func TestApplyStablyDegradedIsIdempotent(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	e := applyEngine(t, home, &pkgmgr.MockManager{NameV: "apt", DetectV: true}, &out)
	e.ManagerOK = false
	e.Manager = nil

	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n[modules.fzf]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)

	res, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if !errors.Is(err, engine.ErrDegraded) {
		t.Fatalf("first apply err = %v, want ErrDegraded", err)
	}
	if !res.Changed {
		t.Fatal("first apply made no change")
	}
	initBash := filepath.Join(home, ".config", "omnishell", "init.bash")
	body, rerr := os.ReadFile(initBash)
	if rerr != nil {
		t.Fatalf("init.bash: %v", rerr)
	}
	if strings.Contains(string(body), "omnishell:fzf") {
		t.Fatalf("degraded fzf leaked into init.bash:\n%s", body)
	}

	info1, _ := os.Stat(initBash)
	backups1, _ := os.ReadDir(filepath.Join(home, ".config", "omnishell", "backups"))

	res2, err2 := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if !errors.Is(err2, engine.ErrDegraded) {
		t.Fatalf("second apply err = %v, want ErrDegraded", err2)
	}
	if res2.Changed {
		t.Fatal("second apply reported a change on a stably-degraded config")
	}
	info2, _ := os.Stat(initBash)
	if !info1.ModTime().Equal(info2.ModTime()) {
		t.Fatal("second apply rewrote init.bash")
	}
	backups2, _ := os.ReadDir(filepath.Join(home, ".config", "omnishell", "backups"))
	if len(backups2) != len(backups1) {
		t.Fatalf("second apply created a new backup dir (%d -> %d)", len(backups1), len(backups2))
	}

	rep, derr := e.Doctor(cfg, cfgPath, lockPath)
	if derr != nil {
		t.Fatal(derr)
	}
	codes := map[string]bool{}
	for _, f := range rep.Findings {
		codes[f.Code] = true
	}
	if !codes["module-degraded:fzf"] {
		t.Fatalf("doctor missing module-degraded:fzf: %+v", rep.Findings)
	}
	if codes["initfile-stale:bash"] || codes["pending-apply:fzf"] {
		t.Fatalf("doctor emitted redundant findings for a stably-degraded module: %+v", rep.Findings)
	}
}

func TestApplyDryRunWritesNothing(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	e := applyEngine(t, home, &pkgmgr.MockManager{NameV: "apt", DetectV: true}, &out)
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)

	res, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{DryRun: true, Yes: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || !strings.Contains(res.PlanText, "install") {
		t.Fatalf("dry-run result wrong: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "omnishell", "init.bash")); !os.IsNotExist(err) {
		t.Fatal("dry-run wrote init.bash")
	}
}

func TestApplyConfigChangeNeedsNoForce(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	e := applyEngine(t, home, &pkgmgr.MockManager{NameV: "apt", DetectV: true}, &out)
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)
	if _, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatal(err)
	}

	// A plain config change (no tampering of init.bash) must apply without --force.
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n[modules.history]\nenabled=true\n")
	cfg2, _ := config.Load(cfgPath)

	res, err := e.Apply(cfg2, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if err != nil {
		t.Fatalf("plain config change required force: %v", err)
	}
	if !res.Changed {
		t.Fatal("config change made no change")
	}
	body, _ := os.ReadFile(filepath.Join(home, ".config", "omnishell", "init.bash"))
	if !strings.Contains(string(body), "omnishell:history") {
		t.Fatalf("init.bash missing history section:\n%s", body)
	}
}

func TestApplyOverEmptyInitFileNeedsNoForce(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	e := applyEngine(t, home, &pkgmgr.MockManager{NameV: "apt", DetectV: true}, &out)
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)

	// Simulate a leftover zero-byte init file (e.g. an interrupted write or a
	// stray touch) before the first ever apply. It must not trip the guard.
	initBash := filepath.Join(home, ".config", "omnishell", "init.bash")
	writeConfig(t, initBash, "")

	res, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if err != nil {
		t.Fatalf("Apply over empty init file required force: %v\noutput:\n%s", err, out.String())
	}
	if !res.Changed {
		t.Fatal("res.Changed = false")
	}

	body, rerr := os.ReadFile(initBash)
	if rerr != nil {
		t.Fatalf("init.bash not written: %v", rerr)
	}
	if !strings.Contains(string(body), "GENERATED BY omnishell") {
		t.Fatalf("init.bash missing omnishell header:\n%s", body)
	}
	if !strings.Contains(string(body), "# >>> omnishell:completion") {
		t.Fatalf("init.bash missing completion section:\n%s", body)
	}
}

func TestApplyHandEditGuard(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	e := applyEngine(t, home, &pkgmgr.MockManager{NameV: "apt", DetectV: true}, &out)
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)
	if _, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatal(err)
	}

	initBash := filepath.Join(home, ".config", "omnishell", "init.bash")
	orig, _ := os.ReadFile(initBash)
	if err := os.WriteFile(initBash, append(orig, []byte("\n# tampered\n")...), 0o644); err != nil {
		t.Fatal(err)
	}

	// Force a change so Apply wants to write.
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n[modules.history]\nenabled=true\n")
	cfg2, _ := config.Load(cfgPath)

	_, err := e.Apply(cfg2, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if err == nil || !strings.Contains(err.Error(), "force") {
		t.Fatalf("err = %v, want hand-edit guard error", err)
	}

	res, err := e.Apply(cfg2, cfgPath, lockPath, engine.ApplyOptions{Yes: true, Force: true})
	if err != nil {
		t.Fatalf("Apply --force: %v", err)
	}
	if !res.Changed {
		t.Fatal("force apply made no change")
	}
}

// TestApplyHandEditGuardRunsBeforeInstall proves the hand-edit guard aborts the
// run before installPackages, so a hand-edited init file never triggers a sudo
// prompt or a package install (I1).
func TestApplyHandEditGuardRunsBeforeInstall(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	e := applyEngine(t, home, mgr, &out)
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)
	if _, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatal(err)
	}

	initBash := filepath.Join(home, ".config", "omnishell", "init.bash")
	orig, _ := os.ReadFile(initBash)
	if err := os.WriteFile(initBash, append(orig, []byte("\n# tampered\n")...), 0o644); err != nil {
		t.Fatal(err)
	}

	// Now enable fzf, which needs a package the mock manager has not installed.
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.completion]\nenabled=true\n[modules.fzf]\nenabled=true\n")
	cfg2, _ := config.Load(cfgPath)

	mgr.InstallCalls = nil
	_, err := e.Apply(cfg2, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if err == nil || !strings.Contains(err.Error(), "force") {
		t.Fatalf("err = %v, want hand-edit guard error", err)
	}
	if len(mgr.InstallCalls) != 0 {
		t.Fatalf("guard fired but packages were still installed: %+v", mgr.InstallCalls)
	}
}

// engineWithShells is applyEngine with explicit control over which shells are
// Present — needed to simulate a shell disappearing between two Apply runs
// (e.g. its binary was removed from the host, the way zsh gets pulled in as a
// package dependency and later purged).
func engineWithShells(t *testing.T, home string, mgr *pkgmgr.MockManager, out *bytes.Buffer, zshPresent, bashPresent bool) engine.Engine {
	t.Helper()
	reg, err := module.LoadRegistry(nil, "testdata/modules")
	if err != nil {
		t.Fatal(err)
	}
	return engine.Engine{
		Platform: platform.Info{
			OS:        platform.Linux,
			HomeDir:   home,
			ConfigDir: filepath.Join(home, ".config", "omnishell"),
			Shells: []platform.ShellInfo{
				{Name: "zsh", RCPath: filepath.Join(home, ".zshrc"), Present: zshPresent},
				{Name: "bash", RCPath: filepath.Join(home, ".bashrc"), Present: bashPresent},
			},
		},
		Registry:  reg,
		Manager:   mgr,
		ManagerOK: true,
		Runner:    &pkgmgr.MockRunner{},
		Now:       func() time.Time { return time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC) },
		Stdout:    out,
		Stderr:    out,
		Prompt:    func(string) bool { return true },
	}
}

// TestApplyCleansUpShellThatDisappeared covers a bug found by a live
// end-to-end test: a shell that WAS managed (its init file written, its rc
// file hooked) but later disappears from the host (e.g. zsh got pulled in as
// an apt dependency of a module's package and was later removed) left its
// init file and rc marker block behind forever — apply/doctor only ever
// looked at the currently managed shells, so nothing noticed or cleaned up
// the orphan. A later apply must remove both, and leave the still-managed
// shell untouched.
func TestApplyCleansUpShellThatDisappeared(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\n[modules.completion]\nenabled=true\n")
	cfg, _ := config.Load(cfgPath)

	// First apply: both shells present.
	e1 := engineWithShells(t, home, mgr, &out, true, true)
	if _, err := e1.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatalf("first Apply: %v\n%s", err, out.String())
	}
	initZsh := filepath.Join(home, ".config", "omnishell", "init.zsh")
	initBash := filepath.Join(home, ".config", "omnishell", "init.bash")
	if _, err := os.Stat(initZsh); err != nil {
		t.Fatalf("init.zsh not written: %v", err)
	}

	// zsh disappears (its binary was removed from the host) — Doctor must
	// flag it even before another apply runs.
	e2 := engineWithShells(t, home, mgr, &out, false, true)
	rep, err := e2.Doctor(cfg, cfgPath, lockPath)
	if err != nil {
		t.Fatal(err)
	}
	foundStale := false
	for _, f := range rep.Findings {
		if f.Code == "stale-shell:zsh" {
			foundStale = true
		}
	}
	if !foundStale {
		t.Fatalf("Doctor did not report stale-shell:zsh: %+v", rep.Findings)
	}

	// Second apply: zsh no longer present. It must clean up init.zsh and the
	// .zshrc marker block, and leave bash's files untouched.
	out.Reset()
	res, err := e2.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if err != nil {
		t.Fatalf("second Apply: %v\n%s", err, out.String())
	}
	if !res.Changed {
		t.Fatal("cleanup apply reported Changed = false")
	}
	if _, err := os.Stat(initZsh); !os.IsNotExist(err) {
		t.Fatalf("init.zsh should have been removed, stat err = %v", err)
	}
	zshrc, err := os.ReadFile(filepath.Join(home, ".zshrc"))
	if err != nil {
		t.Fatalf("read .zshrc: %v", err)
	}
	if strings.Contains(string(zshrc), "omnishell") {
		t.Fatalf(".zshrc still has the omnishell block:\n%s", zshrc)
	}
	if _, err := os.Stat(initBash); err != nil {
		t.Fatalf("init.bash should be untouched: %v", err)
	}
	bashrc, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	if err != nil {
		t.Fatalf("read .bashrc: %v", err)
	}
	if !strings.Contains(string(bashrc), "omnishell") {
		t.Fatalf(".bashrc lost its omnishell block:\n%s", bashrc)
	}

	newLock, _, err := lockfile.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := newLock.InitFiles["zsh"]; ok {
		t.Fatalf("lock still records init file for zsh: %+v", newLock.InitFiles)
	}
	if _, ok := newLock.RCFiles["zsh"]; ok {
		t.Fatalf("lock still records rc file for zsh: %+v", newLock.RCFiles)
	}

	// Doctor is clean again after the cleanup.
	rep2, err := e2.Doctor(cfg, cfgPath, lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if rep2.HasDrift() {
		t.Fatalf("doctor still reports drift after cleanup: %+v", rep2.Findings)
	}
}

func TestApplyWritesManifestAndBacksUpLockfile(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	e := applyEngine(t, home, mgr, &out)

	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, `
[omnishell]
version = 1
shells = ["bash"]
[modules.completion]
enabled = true
`)
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
	if err != nil {
		t.Fatalf("Apply: %v\n%s", err, out.String())
	}
	if res.BackupDir == "" {
		t.Fatal("res.BackupDir empty")
	}

	m, err := backup.ReadManifest(res.BackupDir)
	if err != nil {
		t.Fatalf("ReadManifest: %v", err)
	}
	if m.Kind != "apply" {
		t.Fatalf("manifest kind = %q, want %q", m.Kind, "apply")
	}
	foundLock := false
	for _, f := range m.Files {
		if f.OriginalPath == lockPath {
			foundLock = true
			if f.ExistedBefore {
				t.Fatalf("first-ever apply's lockfile entry has ExistedBefore=true, want false")
			}
		}
	}
	if !foundLock {
		t.Fatalf("manifest does not record %s: %+v", lockPath, m.Files)
	}
}

func applyFzf(t *testing.T, mgr *pkgmgr.MockManager, runner pkgmgr.Runner) (engine.Result, error) {
	t.Helper()
	return applyModule(t, "fzf", mgr, runner)
}

func applyModule(t *testing.T, id string, mgr *pkgmgr.MockManager, runner pkgmgr.Runner) (engine.Result, error) {
	t.Helper()
	home := t.TempDir()
	var out bytes.Buffer
	e := applyEngine(t, home, mgr, &out)
	e.Runner = runner
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules."+id+"]\nenabled=true\n")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true})
}

func moduleResult(t *testing.T, res engine.Result, id string) engine.ModuleResult {
	t.Helper()
	for _, m := range res.Modules {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("no result for module %q in %+v", id, res.Modules)
	return engine.ModuleResult{}
}

func TestApplyFallsBackWhenPackageUnavailable(t *testing.T) {
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}, Unavailable: map[string]bool{"fzf": true}}
	runner := &pkgmgr.MockRunner{}
	res, err := applyFzf(t, mgr, runner)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := moduleResult(t, res, "fzf").Status; got != "applied" {
		t.Fatalf("fzf status = %q, want applied", got)
	}
	if len(mgr.InstallCalls) != 0 {
		t.Fatalf("unavailable package must not be installed: %+v", mgr.InstallCalls)
	}
	if len(runner.Calls) == 0 || !strings.Contains(runner.Calls[0], " clone ") {
		t.Fatalf("fallback not attempted; runner calls = %v", runner.Calls)
	}
}

func TestApplyNamesBothAttemptsWhenFallbackFails(t *testing.T) {
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}, Unavailable: map[string]bool{"fzf": true}}
	runner := &substrFailRunner{substr: " clone ", err: errors.New("network unreachable")}
	res, err := applyFzf(t, mgr, runner)
	if !errors.Is(err, engine.ErrDegraded) {
		t.Fatalf("err = %v, want ErrDegraded", err)
	}
	mr := moduleResult(t, res, "fzf")
	if mr.Status != "degraded" {
		t.Fatalf("fzf status = %q, want degraded", mr.Status)
	}
	for _, want := range []string{"apt", "fzf", "unavailable", "fallback", "network unreachable"} {
		if !strings.Contains(mr.Note, want) {
			t.Fatalf("note %q does not mention %q", mr.Note, want)
		}
	}
}

func TestApplyDegradesWithPrerequisiteMessageBeforeBuilding(t *testing.T) {
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	runner := &pkgmgr.MockRunner{Responses: map[string]pkgmgr.MockResponse{
		"cargo --version": {Out: []byte("cargo 1.75.0 (1d8b05cdd 2023-11-20)\n")},
		"cmake --version": {Err: errors.New("exec: \"cmake\": executable file not found in $PATH")},
	}}
	res, err := applyModule(t, "cargo-built", mgr, runner)
	if !errors.Is(err, engine.ErrDegraded) {
		t.Fatalf("err = %v, want ErrDegraded", err)
	}
	mr := moduleResult(t, res, "cargo-built")
	if mr.Status != "degraded" {
		t.Fatalf("status = %q, want degraded", mr.Status)
	}
	for _, want := range []string{"cargo >= 1.85 (found 1.75.0)", "cmake (not found)"} {
		if !strings.Contains(mr.Note, want) {
			t.Fatalf("note %q does not mention %q", mr.Note, want)
		}
	}
	for _, c := range runner.Calls {
		if strings.HasPrefix(c, "git ") || strings.HasPrefix(c, "cargo install") {
			t.Fatalf("build attempted despite missing prerequisites: %v", runner.Calls)
		}
	}
}

func TestApplyKeepsRealInstallErrorWithoutFallback(t *testing.T) {
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}, InstallErr: errors.New("sudo: a password is required")}
	runner := &pkgmgr.MockRunner{}
	res, err := applyFzf(t, mgr, runner)
	if !errors.Is(err, engine.ErrDegraded) {
		t.Fatalf("err = %v, want ErrDegraded", err)
	}
	mr := moduleResult(t, res, "fzf")
	if !strings.Contains(mr.Note, "sudo: a password is required") {
		t.Fatalf("real error hidden: %q", mr.Note)
	}
	if len(runner.Calls) != 0 {
		t.Fatalf("a real install failure must not trigger the fallback: %v", runner.Calls)
	}
}

// substrFailRunner fails every command whose argv contains substr and
// succeeds for the rest. The clone destination depends on the sandbox HOME, so
// an exact-argv MockRunner response cannot target it.
type substrFailRunner struct {
	substr string
	err    error
}

func (r *substrFailRunner) Run(name string, args ...string) ([]byte, error) {
	if strings.Contains(name+" "+strings.Join(args, " ")+" ", r.substr) {
		return nil, r.err
	}
	return nil, nil
}

func (r *substrFailRunner) Look(string) (string, error) { return "", errors.New("not found") }

func TestApplyAnnouncesFallbackReplacingPackage(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}, Unavailable: map[string]bool{"fzf": true}}
	e := applyEngine(t, home, mgr, &out)
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	lockPath := filepath.Join(home, ".config", "omnishell", "state.lock.json")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.fzf]\nenabled=true\n")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Apply(cfg, cfgPath, lockPath, engine.ApplyOptions{Yes: true}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if want := "fzf: not available via apt, building from git (ref v0.1.0)"; !strings.Contains(out.String(), want) {
		t.Fatalf("output lacks %q:\n%s", want, out.String())
	}
}

// fzfSandbox is an apply sandbox whose only module is the fzf fixture, which
// pins ref v0.1.0 and falls back to a git clone when apt lacks the package.
type fzfSandbox struct {
	e                 engine.Engine
	mgr               *pkgmgr.MockManager
	home              string
	cfgPath, lockPath string
	out               *bytes.Buffer
}

const fzfRepo = "https://github.com/junegunn/fzf.git"

func newFzfSandbox(t *testing.T, runner pkgmgr.Runner) fzfSandbox {
	t.Helper()
	home := t.TempDir()
	out := &bytes.Buffer{}
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}, Unavailable: map[string]bool{"fzf": true}}
	e := applyEngine(t, home, mgr, out)
	e.Runner = runner
	cfgPath := filepath.Join(home, ".config", "omnishell", "config.toml")
	writeConfig(t, cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.fzf]\nenabled=true\n")
	return fzfSandbox{e: e, mgr: mgr, home: home, cfgPath: cfgPath, lockPath: filepath.Join(home, ".config", "omnishell", "state.lock.json"), out: out}
}

func (s fzfSandbox) cloneDir() string {
	return filepath.Join(s.home, ".config", "omnishell", "vendor", "fzf")
}

// populateClone simulates a git clone that an earlier apply left behind; the
// mock runner cannot create one.
func (s fzfSandbox) populateClone(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(s.cloneDir(), ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.cloneDir(), "install"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// populatePlainDir creates a non-empty directory that is not a git clone.
func (s fzfSandbox) populatePlainDir(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(s.cloneDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.cloneDir(), "install"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (s fzfSandbox) applyWith(t *testing.T, opts engine.ApplyOptions) (engine.Result, error) {
	t.Helper()
	cfg, err := config.Load(s.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	return s.e.Apply(cfg, s.cfgPath, s.lockPath, opts)
}

func (s fzfSandbox) apply(t *testing.T) (engine.Result, error) {
	t.Helper()
	return s.applyWith(t, engine.ApplyOptions{Yes: true})
}

func (s fzfSandbox) lockState(t *testing.T) lockfile.ModuleState {
	t.Helper()
	lock, ok, err := lockfile.Load(s.lockPath)
	if err != nil || !ok {
		t.Fatalf("lock: ok=%v err=%v", ok, err)
	}
	return lock.Modules["fzf"]
}

func (s fzfSandbox) statusKey() string {
	return "git -C " + s.cloneDir() + " status --porcelain --untracked-files=no"
}

func (s fzfSandbox) fetchKey() string {
	return "git -C " + s.cloneDir() + " fetch --depth 1 " + fzfRepo + " refs/tags/v0.1.0"
}

func (s fzfSandbox) initBash(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(s.home, ".config", "omnishell", "init.bash"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (s fzfSandbox) findings(t *testing.T) map[string]string {
	t.Helper()
	cfg, err := config.Load(s.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := s.e.Doctor(cfg, s.cfgPath, s.lockPath)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]string{}
	for _, f := range rep.Findings {
		codes[f.Code] = f.Severity
	}
	return codes
}

func anyCallContains(calls []string, sub string) bool {
	for _, c := range calls {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

func TestApplyRecordsTheFallbackRefOnAFreshClone(t *testing.T) {
	s := newFzfSandbox(t, &pkgmgr.MockRunner{})
	if _, err := s.apply(t); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := s.lockState(t).FallbackRef; got != "v0.1.0" {
		t.Fatalf("recorded fallback ref = %q, want v0.1.0", got)
	}
}

func TestApplyUpdatesAnExistingCloneOnceAndThenSettles(t *testing.T) {
	runner := &pkgmgr.MockRunner{}
	s := newFzfSandbox(t, runner)
	s.populateClone(t) // a clone from before the lockfile recorded refs

	if _, err := s.apply(t); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if !anyCallContains(runner.Calls, "fetch --depth 1 "+fzfRepo+" refs/tags/v0.1.0") || !anyCallContains(runner.Calls, "checkout --detach FETCH_HEAD") {
		t.Fatalf("the clone was not moved to the pinned tag from the manifest's repo: %v", runner.Calls)
	}
	if !strings.Contains(s.out.String(), "updating fzf fallback to v0.1.0") {
		t.Fatalf("output lacks the update line:\n%s", s.out.String())
	}
	if got := s.lockState(t).FallbackRef; got != "v0.1.0" {
		t.Fatalf("recorded fallback ref = %q, want v0.1.0", got)
	}

	before := len(runner.Calls)
	if _, err := s.apply(t); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if len(runner.Calls) != before {
		t.Fatalf("the second apply must be a no-op, but ran: %v", runner.Calls[before:])
	}
}

func TestApplyKeepsAModifiedFallbackCloneAndSettles(t *testing.T) {
	runner := &pkgmgr.MockRunner{}
	s := newFzfSandbox(t, runner)
	runner.Responses = map[string]pkgmgr.MockResponse{s.statusKey(): {Out: []byte(" M install\n")}}
	s.populateClone(t)

	res, err := s.apply(t)
	if err != nil {
		t.Fatalf("a modified clone must not fail the apply: %v", err)
	}
	if got := moduleResult(t, res, "fzf").Status; got != "applied" {
		t.Fatalf("fzf status = %q, want applied", got)
	}
	if !strings.Contains(s.out.String(), "has local changes") {
		t.Fatalf("output lacks the note:\n%s", s.out.String())
	}
	if anyCallContains(runner.Calls, "fetch") {
		t.Fatalf("a modified clone must not be fetched: %v", runner.Calls)
	}
	if st := s.lockState(t); st.FallbackRef != "" || st.FallbackSkippedRef != "v0.1.0" {
		t.Fatalf("lock state = %+v, want no built ref and the declined ref v0.1.0", st)
	}

	// The decision is remembered: nothing is planned again until the manifest
	// pins another ref, and doctor reports a notice instead of drift.
	before := len(runner.Calls)
	res2, err := s.apply(t)
	if err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if res2.Changed || len(runner.Calls) != before {
		t.Fatalf("the second apply must be a no-op; changed=%v calls=%v", res2.Changed, runner.Calls[before:])
	}
	codes := s.findings(t)
	if codes["fallback-modified:fzf"] != engine.SeverityNotice {
		t.Fatalf("doctor lacks the fallback-modified notice: %v", codes)
	}
	if _, drift := codes["pending-apply:fzf"]; drift {
		t.Fatalf("a declined update must not stay pending drift: %v", codes)
	}
}

func TestApplyKeepsTheModuleWhenTheFallbackUpdateFails(t *testing.T) {
	runner := &pkgmgr.MockRunner{}
	s := newFzfSandbox(t, runner)
	runner.Responses = map[string]pkgmgr.MockResponse{
		s.fetchKey(): {Err: errors.New("network down")},
		strings.Replace(s.fetchKey(), "refs/tags/", "refs/heads/", 1): {Err: errors.New("network down")},
	}
	s.populateClone(t)

	res, err := s.apply(t)
	if err != nil {
		t.Fatalf("a failed update keeps the installed version and must not fail the apply: %v", err)
	}
	if got := moduleResult(t, res, "fzf").Status; got != "applied" {
		t.Fatalf("fzf status = %q, want applied", got)
	}
	if !strings.Contains(s.initBash(t), "omnishell:fzf") {
		t.Fatal("the working tool's shell integration must stay in init.bash after a failed update")
	}
	if out := s.out.String(); !strings.Contains(out, "fallback update to v0.1.0 failed") || !strings.Contains(out, "network down") {
		t.Fatalf("output lacks the failure:\n%s", out)
	}
	if got := s.lockState(t).FallbackRef; got != "" {
		t.Fatalf("recorded fallback ref = %q, want it unchanged so the next apply retries", got)
	}

	runner.Responses = nil // the network is back
	if _, err := s.apply(t); err != nil {
		t.Fatalf("retry Apply: %v", err)
	}
	if got := s.lockState(t).FallbackRef; got != "v0.1.0" {
		t.Fatalf("after the retry the recorded ref = %q, want v0.1.0", got)
	}
}

func TestApplyNeverRunsGitInADirectoryThatIsNotAClone(t *testing.T) {
	runner := &pkgmgr.MockRunner{}
	s := newFzfSandbox(t, runner)
	s.populatePlainDir(t)

	if _, err := s.apply(t); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if anyCallContains(runner.Calls, " -C ") {
		t.Fatalf("git must not run in a directory that is not a clone: %v", runner.Calls)
	}
	if !strings.Contains(s.out.String(), "not a git clone") {
		t.Fatalf("output lacks the note:\n%s", s.out.String())
	}
}

func TestApplyWithoutPackagesKeepsTheRecordedFallbackRef(t *testing.T) {
	s := newFzfSandbox(t, &pkgmgr.MockRunner{})
	if _, err := s.apply(t); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	// A config change forces a re-apply; doctor --fix runs apply without
	// packages, and that must not forget which ref the clone was built from.
	writeConfig(t, s.cfgPath, "[omnishell]\nversion=1\nshells=[\"bash\"]\n[modules.fzf]\nenabled=true\n[modules.fzf.options]\nctrl_t=true\n")
	if _, err := s.applyWith(t, engine.ApplyOptions{Yes: true, NoPackages: true}); err != nil {
		t.Fatalf("Apply without packages: %v", err)
	}
	if got := s.lockState(t).FallbackRef; got != "v0.1.0" {
		t.Fatalf("recorded fallback ref = %q, want v0.1.0 to survive a no-packages apply", got)
	}
}

func TestApplySwitchingToARealPackageClearsTheFallbackRef(t *testing.T) {
	s := newFzfSandbox(t, &pkgmgr.MockRunner{})
	if _, err := s.apply(t); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	s.mgr.Unavailable = map[string]bool{} // apt can provide fzf now
	if _, err := s.apply(t); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if got := s.lockState(t).FallbackRef; got != "" {
		t.Fatalf("recorded fallback ref = %q, want it cleared once a real package is used", got)
	}
}

func TestDoctorReportsAnOutdatedFallbackClone(t *testing.T) {
	s := newFzfSandbox(t, &pkgmgr.MockRunner{})
	if _, err := s.apply(t); err != nil { // fresh clone, records v0.1.0
		t.Fatalf("Apply: %v", err)
	}
	s.populateClone(t)
	lock, _, err := lockfile.Load(s.lockPath)
	if err != nil {
		t.Fatal(err)
	}
	st := lock.Modules["fzf"]
	st.FallbackRef = "v0.0.9"
	lock.Modules["fzf"] = st
	if err := lock.Write(s.lockPath); err != nil {
		t.Fatal(err)
	}

	codes := s.findings(t)
	if codes["fallback-outdated:fzf"] != engine.SeverityNotice {
		t.Fatalf("doctor lacks the fallback-outdated notice: %v", codes)
	}
	if _, bad := codes["packages-missing:fzf"]; bad {
		t.Fatalf("an outdated clone must not be reported as a missing package: %v", codes)
	}
	if _, ok := codes["pending-apply:fzf"]; !ok {
		t.Fatalf("doctor lacks pending-apply for the outdated clone: %v", codes)
	}
}
