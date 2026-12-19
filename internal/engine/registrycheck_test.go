package engine_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/config"
	"github.com/JtheGunner/omnishell/internal/engine"
	"github.com/JtheGunner/omnishell/internal/module"
	"github.com/JtheGunner/omnishell/internal/pkgmgr"
)

const regTestManifest = "platforms = [\"macos\", \"linux\"]\nshells = [\"zsh\", \"bash\"]\n\n[module]\nid = \"regmod\"\nname = \"Regmod\"\ndescription = \"d\"\nversion = \"1.0.0\"\nschema = 1\n"

func hashHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// writeRegistryModule creates a pristine registry module "regmod" with a
// manifest and an executable hook and returns the modules dir.
func writeRegistryModule(t *testing.T) (modulesDir, modDir string) {
	t.Helper()
	modulesDir = t.TempDir()
	modDir = filepath.Join(modulesDir, "regmod")
	if err := os.MkdirAll(filepath.Join(modDir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	hook := "#!/bin/sh\ntrue\n"
	writeFileT(t, filepath.Join(modDir, "manifest.toml"), regTestManifest, 0o644)
	writeFileT(t, filepath.Join(modDir, "hooks", "check.sh"), hook, 0o755)
	if err := os.Chmod(filepath.Join(modDir, "hooks", "check.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	meta := fmt.Sprintf("registry_url = \"https://example.com/reg\"\nversion = \"1.0.0\"\narchive_sha256 = %q\n\n"+
		"[decisions]\nallow_hooks = true\n\n"+
		"[[files]]\npath = \"manifest.toml\"\nsha256 = %q\nexecutable = false\n\n"+
		"[[files]]\npath = \"hooks/check.sh\"\nsha256 = %q\nexecutable = true\n",
		hashHex("archive"), hashHex(regTestManifest), hashHex(hook))
	writeFileT(t, filepath.Join(modDir, module.RegistryMetaFile), meta, 0o644)
	return modulesDir, modDir
}

func doctorRegistry(t *testing.T, modulesDir string) engine.DoctorReport {
	t.Helper()
	home := t.TempDir()
	var out bytes.Buffer
	mgr := &pkgmgr.MockManager{NameV: "apt", DetectV: true, Installed: map[string]bool{}}
	e := removeHookEngine(t, home, modulesDir, mgr, &pkgmgr.MockRunner{}, &out)
	rep, err := e.Doctor(config.Config{}, filepath.Join(home, "config.toml"), filepath.Join(home, "state.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func TestDoctorRegistryModuleDrift(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(t *testing.T, modDir string)
		want   string
	}{
		{"changed file", func(t *testing.T, d string) {
			writeFileT(t, filepath.Join(d, "manifest.toml"), regTestManifest+"# edit\n", 0o644)
		}, "changed file manifest.toml"},
		{"missing file", func(t *testing.T, d string) {
			if err := os.Remove(filepath.Join(d, "hooks", "check.sh")); err != nil {
				t.Fatal(err)
			}
		}, "missing file hooks/check.sh"},
		{"additional file", func(t *testing.T, d string) {
			writeFileT(t, filepath.Join(d, "hooks", "extra.sh"), "x", 0o644)
		}, "additional file hooks/extra.sh"},
		{"execute permission", func(t *testing.T, d string) {
			if err := os.Chmod(filepath.Join(d, "hooks", "check.sh"), 0o644); err != nil {
				t.Fatal(err)
			}
		}, "execute permission of hooks/check.sh changed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			modulesDir, modDir := writeRegistryModule(t)
			tc.mutate(t, modDir)
			rep := doctorRegistry(t, modulesDir)
			f, ok := findCode(rep, "registry-module-drift:regmod")
			if !ok || f.Severity != engine.SeverityDrift {
				t.Fatalf("no drift finding: %+v", rep.Findings)
			}
			if !strings.Contains(f.Message, tc.want) || !strings.Contains(f.Message, "omnishell registry install") {
				t.Fatalf("message = %q, want %q and install hint", f.Message, tc.want)
			}
			if _, blocked := rep.DriftFixability(); len(blocked) != 1 {
				t.Fatalf("registry drift must not be auto-fixable: %+v", rep.Findings)
			}
		})
	}
}

func TestDoctorRegistryModulePristineHasNoDrift(t *testing.T) {
	modulesDir, _ := writeRegistryModule(t)
	rep := doctorRegistry(t, modulesDir)
	if _, ok := findCode(rep, "registry-module-drift:regmod"); ok {
		t.Fatalf("pristine module reported (the record itself must not count as additional): %+v", rep.Findings)
	}
}

func TestDoctorLocalModuleIsNotChecked(t *testing.T) {
	modulesDir, modDir := writeRegistryModule(t)
	if err := os.Remove(filepath.Join(modDir, module.RegistryMetaFile)); err != nil {
		t.Fatal(err)
	}
	writeFileT(t, filepath.Join(modDir, "extra.txt"), "x", 0o644)
	rep := doctorRegistry(t, modulesDir)
	if _, ok := findCode(rep, "registry-module-drift:regmod"); ok {
		t.Fatalf("local module checked: %+v", rep.Findings)
	}
}

func writeFileT(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}
