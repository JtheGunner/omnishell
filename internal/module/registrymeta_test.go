package module_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JtheGunner/omnishell/internal/module"
)

const testHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validMeta(allowHooks bool) string {
	allow := "false"
	if allowHooks {
		allow = "true"
	}
	return "registry_url = \"https://registry.example.com/omnishell\"\n" +
		"version = \"1.2.0\"\n" +
		"archive_sha256 = \"" + testHash + "\"\n\n" +
		"[decisions]\nallow_hooks = " + allow + "\n\n" +
		"[[files]]\npath = \"manifest.toml\"\nsha256 = \"" + testHash + "\"\nexecutable = false\n\n" +
		"[[files]]\npath = \"hooks/check.sh\"\nsha256 = \"" + testHash + "\"\nexecutable = true\n"
}

func TestParseRegistryMetaValid(t *testing.T) {
	m, err := module.ParseRegistryMeta([]byte(validMeta(true)))
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != "1.2.0" || !m.Decisions.AllowHooks || len(m.Files) != 2 || !m.Files[1].Executable {
		t.Fatalf("unexpected parse: %+v", m)
	}
}

func TestParseRegistryMetaRejects(t *testing.T) {
	valid := validMeta(false)
	cases := map[string]string{
		"unknown key":      valid + "\nextra = 1\n",
		"unknown decision": strings.Replace(valid, "allow_hooks = false", "allow_hooks = false\nbogus = true", 1),
		"http url":         strings.Replace(valid, "https://", "http://", 1),
		"no version":       strings.Replace(valid, "version = \"1.2.0\"", "version = \"\"", 1),
		"short archive":    strings.Replace(valid, "archive_sha256 = \""+testHash+"\"", "archive_sha256 = \"abc\"", 1),
		"upper hash":       strings.Replace(valid, "archive_sha256 = \""+testHash, "archive_sha256 = \""+strings.ToUpper(testHash), 1),
		"parent path":      strings.Replace(valid, "\"hooks/check.sh\"", "\"../x\"", 1),
		"absolute path":    strings.Replace(valid, "\"hooks/check.sh\"", "\"/etc/passwd\"", 1),
		"record itself":    strings.Replace(valid, "\"hooks/check.sh\"", "\".registry.toml\"", 1),
		"duplicate path":   strings.Replace(valid, "\"hooks/check.sh\"", "\"manifest.toml\"", 1),
		"no files":         "registry_url = \"https://r.example\"\nversion = \"1\"\narchive_sha256 = \"" + testHash + "\"\n",
		"not toml":         "= = =",
	}
	for name, in := range cases {
		if _, err := module.ParseRegistryMeta([]byte(in)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestParseRegistryMetaAllowHooksDefaultsFalse(t *testing.T) {
	in := strings.Replace(validMeta(false), "[decisions]\nallow_hooks = false\n", "", 1)
	m, err := module.ParseRegistryMeta([]byte(in))
	if err != nil || m.Decisions.AllowHooks {
		t.Fatalf("err=%v meta=%+v", err, m)
	}
}

func writeUserModule(t *testing.T, dir, id, meta string) {
	t.Helper()
	mod := filepath.Join(dir, id)
	if err := os.MkdirAll(filepath.Join(mod, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "platforms = [\"macos\", \"linux\"]\nshells = [\"zsh\", \"bash\"]\nrequires = []\nafter = []\n\n[module]\nid = \"" + id +
		"\"\nname = \"X\"\ndescription = \"x\"\nversion = \"1.0.0\"\nschema = 1\n\n[[packages.fallback]]\ntype = \"git\"\nrepo = \"https://example.com/x.git\"\nref = \"v1\"\ndest = \"{{.VendorDir}}/x\"\n"
	files := map[string]string{"manifest.toml": manifest, "zsh.tmpl": "echo hi\n", "hooks/check.sh": "true\n"}
	if meta != "" {
		files[".registry.toml"] = meta
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(mod, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadRegistryRegistryModuleGated(t *testing.T) {
	dir := t.TempDir()
	writeUserModule(t, dir, "remote", validMeta(false))
	reg, err := module.LoadRegistry(nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := reg.Get("remote")
	if !ok || m.Registry == nil {
		t.Fatalf("registry module not loaded as such: ok=%v", ok)
	}
	if m.HasHook("check") {
		t.Error("gated module must have no hooks")
	}
	if _, err := m.ReadHook("check"); err == nil {
		t.Error("gated ReadHook must fail")
	}
	if len(m.Gated().Manifest.Packages.Fallback) != 0 {
		t.Error("gated module must lose fallbacks")
	}
	if len(m.Manifest.Packages.Fallback) != 1 {
		t.Error("Gated must not modify the receiver")
	}
}

func TestLoadRegistryRegistryModuleAllowed(t *testing.T) {
	dir := t.TempDir()
	writeUserModule(t, dir, "remote", validMeta(true))
	reg, err := module.LoadRegistry(nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := reg.Get("remote")
	if !m.HasHook("check") || len(m.Gated().Manifest.Packages.Fallback) != 1 {
		t.Error("allowed registry module must behave like a local one")
	}
}

func TestLoadRegistryBrokenRecordSkipsModule(t *testing.T) {
	dir := t.TempDir()
	writeUserModule(t, dir, "remote", "version = [")
	reg, err := module.LoadRegistry(nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get("remote"); ok {
		t.Fatal("module with broken .registry.toml must not load")
	}
	mal := reg.Malformed()
	if len(mal) != 1 || !strings.Contains(mal[0], ".registry.toml") {
		t.Fatalf("malformed = %v", mal)
	}
}

func TestLoadRegistryLocalModuleUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeUserModule(t, dir, "local", "")
	reg, err := module.LoadRegistry(nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := reg.Get("local")
	if !ok || m.Registry != nil || !m.HasHook("check") || len(m.Gated().Manifest.Packages.Fallback) != 1 {
		t.Fatalf("local module must be untouched: ok=%v", ok)
	}
}
