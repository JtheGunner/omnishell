package cli_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/omnishell/internal/cli"
	"github.com/JtheGunner/omnishell/internal/module"
)

var regNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

type regFile struct {
	name string
	body string
	exec bool
}

func regArchive(t *testing.T, files ...regFile) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		mode := int64(0o644)
		if f.exec {
			mode = 0o755
		}
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(f.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(f.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func regManifest(id, version, extra string) string {
	return fmt.Sprintf("platforms = [\"macos\", \"linux\"]\nshells = [\"zsh\", \"bash\"]\n\n[module]\nid = %q\nname = %q\nversion = %q\nschema = 1\n%s", id, "Test "+id, version, extra)
}

func regSum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// regServer is one fake registry: a signed index plus archives by path.
type regServer struct {
	url   string
	pub   ed25519.PublicKey
	priv  ed25519.PrivateKey
	files map[string][]byte
	// mods are the [[modules]] entries as index text.
	mods  strings.Builder
	calls int
}

func newRegServer(t *testing.T, url string) *regServer {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &regServer{url: url, pub: pub, priv: priv, files: map[string][]byte{}}
}

// add publishes archive as id/version; sha256 may be overridden to simulate a
// wrong checksum.
func (s *regServer) add(id, version string, archive []byte, sha string) {
	if sha == "" {
		sha = regSum(archive)
	}
	name := id + "-" + version + ".tar.gz"
	s.files[name] = archive
	fmt.Fprintf(&s.mods, "\n[[modules]]\nid = %q\nversion = %q\narchive = %q\nsha256 = %q\n", id, version, name, sha)
}

func (s *regServer) Do(req *http.Request) (*http.Response, error) {
	s.calls++
	base, _ := url.Parse(s.url)
	path := strings.TrimPrefix(strings.TrimPrefix(req.URL.Path, base.Path), "/")
	index := fmt.Sprintf("[index]\nsequence = 1\nexpires = 2027-01-01T00:00:00Z\n%s", s.mods.String())
	var body []byte
	status := http.StatusOK
	switch path {
	case "index.toml":
		body = []byte(index)
	case "index.toml.sig":
		body = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, []byte(index))))
	default:
		b, ok := s.files[path]
		body, status = b, http.StatusOK
		if !ok {
			status = http.StatusNotFound
		}
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
}

// Download serves archives to modarchive.Fetch.
func (s *regServer) Download(rawURL string, dst io.Writer, _ int64) error {
	name := rawURL[strings.LastIndex(rawURL, "/")+1:]
	data, ok := s.files[name]
	if !ok {
		return fmt.Errorf("404 %s", name)
	}
	_, err := dst.Write(data)
	return err
}

// multiClient routes requests to the server whose host matches.
type multiClient map[string]*regServer

func (m multiClient) Do(req *http.Request) (*http.Response, error) {
	s, ok := m[req.URL.Host]
	if !ok {
		return nil, fmt.Errorf("unexpected host %s", req.URL.Host)
	}
	return s.Do(req)
}

func (m multiClient) Download(rawURL string, dst io.Writer, limit int64) error {
	for host, s := range m {
		if strings.Contains(rawURL, "//"+host+"/") {
			return s.Download(rawURL, dst, limit)
		}
	}
	return fmt.Errorf("unexpected url %s", rawURL)
}

type regEnv struct {
	configDir string
	modules   string
	servers   multiClient
	terminal  bool
	answer    bool
	prompts   int
	question  string
}

// setupRegistryTest prepares an initialised sandbox with the given registries
// (name -> server) pinned in config.toml.
func setupRegistryTest(t *testing.T, servers map[string]*regServer) *regEnv {
	t.Helper()
	home, cfgPath := setupModuleCLITest(t)
	cli.SetLookPathForTest(zshPresentLookPath)
	var out, errb bytes.Buffer
	if code := cli.Execute([]string{"init"}, &out, &errb); code != 0 {
		t.Fatalf("init exit %d: %s", code, errb.String())
	}
	env := &regEnv{
		configDir: filepath.Join(home, ".config", "omnishell"),
		servers:   multiClient{},
		terminal:  true,
	}
	env.modules = filepath.Join(env.configDir, "modules")
	var cfg strings.Builder
	for name, s := range servers {
		fmt.Fprintf(&cfg, "\n[registries.%s]\nurl = %q\nkeys = [%q]\n", name, s.url, base64.StdEncoding.EncodeToString(s.pub))
		host := strings.TrimPrefix(s.url, "https://")
		host = host[:strings.Index(host+"/", "/")]
		env.servers[host] = s
	}
	f, err := os.OpenFile(cfgPath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(cfg.String()); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	cli.SetRegistryDepsForTest(cli.RegistryDeps{
		HTTPClient:      env.servers,
		Downloader:      env.servers,
		Now:             func() time.Time { return regNow },
		StdinIsTerminal: func() bool { return env.terminal },
	})
	cli.SetPromptForTest(func(q string) bool { env.prompts++; env.question = q; return env.answer })
	t.Cleanup(func() {
		cli.SetRegistryDepsForTest(cli.RegistryDeps{})
		cli.SetPromptForTest(nil)
	})
	return env
}

func (e *regEnv) run(args ...string) (stdout, stderr string, code int) {
	var out, errb bytes.Buffer
	code = cli.Execute(append([]string{"registry", "install"}, args...), &out, &errb)
	return out.String(), errb.String(), code
}

func simpleArchive(t *testing.T, id, version, template string) []byte {
	return regArchive(t,
		regFile{name: "manifest.toml", body: regManifest(id, version, "")},
		regFile{name: "zsh.tmpl", body: template},
		regFile{name: "bash.tmpl", body: template},
	)
}

const regURL = "https://modules.example.com/omnishell"

func TestRegistryInstallPutsModuleInPlaceWithRecord(t *testing.T) {
	s := newRegServer(t, regURL)
	arch := regArchive(t,
		regFile{name: "manifest.toml", body: regManifest("greeter", "1.2.0", "[packages]\nbrew = [\"hello-pkg\"]\n")},
		regFile{name: "zsh.tmpl", body: "echo greeter-zsh-body\n"},
		regFile{name: "hooks/install.sh", body: "#!/bin/sh\necho hook-body-text\n", exec: true},
	)
	s.add("greeter", "1.2.0", arch, "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})

	out, errOut, code := env.run("greeter", "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s\n%s", code, errOut, out)
	}
	for _, want := range []string{"hello-pkg", "greeter-zsh-body", "hook-body-text", "will NOT run", "hooks/install.sh", "Installed greeter 1.2.0"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "This is no sandbox") {
		t.Errorf("sandbox warning shown without --allow-hooks:\n%s", out)
	}

	dir := filepath.Join(env.modules, "greeter")
	data, err := os.ReadFile(filepath.Join(dir, module.RegistryMetaFile))
	if err != nil {
		t.Fatal(err)
	}
	meta, err := module.ParseRegistryMeta(data)
	if err != nil {
		t.Fatal(err)
	}
	if meta.RegistryURL != regURL || meta.Version != "1.2.0" || meta.ArchiveSHA256 != regSum(arch) || meta.Decisions.AllowHooks {
		t.Errorf("unexpected record: %+v", meta)
	}
	byPath := map[string]module.RegistryFile{}
	for _, f := range meta.Files {
		byPath[f.Path] = f
	}
	if len(byPath) != 3 || !byPath["hooks/install.sh"].Executable || byPath["zsh.tmpl"].Executable {
		t.Errorf("unexpected file records: %+v", meta.Files)
	}
	if byPath["zsh.tmpl"].SHA256 != regSum([]byte("echo greeter-zsh-body\n")) {
		t.Errorf("wrong file hash: %+v", byPath["zsh.tmpl"])
	}

	// It loads as a gated registry module and can be enabled like a user module.
	reg, err := module.LoadRegistry(nil, env.modules)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := reg.Get("greeter")
	if !ok || !m.HooksGated() {
		t.Fatalf("module not loaded as gated registry module (ok=%v)", ok)
	}
	var o, e bytes.Buffer
	if c := cli.Execute([]string{"enable", "greeter"}, &o, &e); c != 0 {
		t.Fatalf("enable exit %d: %s", c, e.String())
	}
	if env.prompts != 0 {
		t.Errorf("--yes still prompted")
	}
}

func TestRegistryInstallAllowHooksIsRecordedAndSaysNoSandbox(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", regArchive(t,
		regFile{name: "manifest.toml", body: regManifest("greeter", "1.0.0", "")},
		regFile{name: "hooks/install.sh", body: "echo x\n", exec: true},
	), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})

	out, errOut, code := env.run("greeter", "--yes", "--allow-hooks")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "This is no sandbox") || !strings.Contains(out, "WILL RUN") {
		t.Errorf("missing sandbox warning:\n%s", out)
	}
	data, _ := os.ReadFile(filepath.Join(env.modules, "greeter", module.RegistryMetaFile))
	meta, err := module.ParseRegistryMeta(data)
	if err != nil || !meta.Decisions.AllowHooks {
		t.Fatalf("allow_hooks not recorded: %v %+v", err, meta)
	}
}

func TestRegistryInstallPreviewEscapesAndCountsPerFile(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("sneaky", "1.0.0", simpleArchive(t, "sneaky", "1.0.0", "echo ok\x1b[2J\u202e\nls \xff\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})

	out, errOut, code := env.run("sneaky", "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, raw := range []string{"\x1b", "\u202e", "\xff"} {
		if strings.Contains(out, raw) {
			t.Errorf("raw %q reached the output", raw)
		}
	}
	for _, want := range []string{`\x1b[2J`, `\u202e`, `\xff`, "WARNING: zsh.tmpl contains 3 ", "WARNING: bash.tmpl contains 3 "} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// The files on disk are the original bytes the preview was made from.
	got, _ := os.ReadFile(filepath.Join(env.modules, "sneaky", "zsh.tmpl"))
	if string(got) != "echo ok\x1b[2J\u202e\nls \xff\n" {
		t.Errorf("installed file differs: %q", got)
	}
}

func TestRegistryInstallNeverOverwritesLocalModule(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("mine", "1.0.0", simpleArchive(t, "mine", "1.0.0", "echo registry\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	dir := filepath.Join(env.modules, "mine")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.toml"), []byte(regManifest("mine", "0.1.0", "")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zsh.tmpl"), []byte("echo local\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, errOut, code := env.run("mine", "--yes", "--allow-hooks", "--override", "--allow-downgrade")
	if code != 1 || !strings.Contains(errOut, "local module") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "zsh.tmpl"))
	if string(got) != "echo local\n" {
		t.Errorf("local module was changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, module.RegistryMetaFile)); err == nil {
		t.Errorf("record written into local module")
	}
}

func TestRegistryInstallBuiltinIdNeedsOverride(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("atuin", "9.0.0", simpleArchive(t, "atuin", "9.0.0", "echo x\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})

	_, errOut, code := env.run("atuin", "--yes")
	if code != 1 || !strings.Contains(errOut, "--override") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(env.modules, "atuin")); err == nil {
		t.Fatal("module installed without --override")
	}
	if _, errOut, code = env.run("atuin", "--yes", "--override"); code != 0 {
		t.Fatalf("with --override: exit %d: %s", code, errOut)
	}
}

func TestRegistryInstallDowngradeNeedsExplicitFlag(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "2.0.0", simpleArchive(t, "greeter", "2.0.0", "echo two\n"), "")
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})

	if _, e, code := env.run("greeter", "--yes"); code != 0 {
		t.Fatalf("install newest: %d %s", code, e)
	}
	data, _ := os.ReadFile(filepath.Join(env.modules, "greeter", "zsh.tmpl"))
	if string(data) != "echo two\n" {
		t.Fatalf("newest version not chosen: %q", data)
	}

	_, errOut, code := env.run("greeter", "--yes", "--version", "1.0.0")
	if code != 1 || !strings.Contains(errOut, "--allow-downgrade") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	data, _ = os.ReadFile(filepath.Join(env.modules, "greeter", "zsh.tmpl"))
	if string(data) != "echo two\n" {
		t.Fatalf("downgrade happened anyway: %q", data)
	}

	if _, e, code := env.run("greeter", "--yes", "--version", "1.0.0", "--allow-downgrade"); code != 0 {
		t.Fatalf("explicit downgrade: %d %s", code, e)
	}
	data, _ = os.ReadFile(filepath.Join(env.modules, "greeter", "zsh.tmpl"))
	if string(data) != "echo one\n" {
		t.Fatalf("downgrade not applied: %q", data)
	}
}

func TestRegistryInstallSameVersionRepairsOwnFolder(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	if _, e, code := env.run("greeter", "--yes"); code != 0 {
		t.Fatalf("install: %d %s", code, e)
	}
	path := filepath.Join(env.modules, "greeter", "zsh.tmpl")
	if err := os.WriteFile(path, []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, e, code := env.run("greeter", "--yes")
	if code != 0 {
		t.Fatalf("repair: %d %s", code, e)
	}
	if !strings.Contains(out, "echo one") {
		t.Errorf("no preview on repair:\n%s", out)
	}
	if data, _ := os.ReadFile(path); string(data) != "echo one\n" {
		t.Errorf("not repaired: %q", data)
	}
}

func TestRegistryInstallChecksumMismatchKeepsExistingFolder(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	if _, e, code := env.run("greeter", "--yes"); code != 0 {
		t.Fatalf("install: %d %s", code, e)
	}

	s.add("greeter", "1.0.1", simpleArchive(t, "greeter", "1.0.1", "echo evil\n"), strings.Repeat("a", 64))
	_, errOut, code := env.run("greeter", "--yes")
	if code != 1 || !strings.Contains(errOut, "checksum") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	data, _ := os.ReadFile(filepath.Join(env.modules, "greeter", "zsh.tmpl"))
	if string(data) != "echo one\n" {
		t.Errorf("existing folder changed: %q", data)
	}
	assertNoLeftovers(t, env.modules, "greeter")
}

func TestRegistryInstallSignatureErrorStopsBeforeDownload(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	other := newRegServer(t, regURL) // different key, same URL
	other.mods.WriteString(s.mods.String())
	other.files = s.files
	env.servers["modules.example.com"] = other

	_, errOut, code := env.run("greeter", "--yes")
	if code != 1 || !strings.Contains(errOut, "signature") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	assertNoLeftovers(t, env.modules, "")
}

func TestRegistryInstallWithoutYesNeedsTerminalAndTouchesNothing(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	env.terminal = false

	_, errOut, code := env.run("greeter")
	if code != 1 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if s.calls != 0 {
		t.Errorf("network used before the terminal check: %d calls", s.calls)
	}
	assertNoLeftovers(t, env.modules, "")
}

func TestRegistryInstallDeclinedPromptInstallsNothing(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	env.answer = false

	out, _, code := env.run("greeter")
	if code != 1 || env.prompts != 1 {
		t.Fatalf("exit %d, prompts %d", code, env.prompts)
	}
	if !strings.Contains(out, "echo one") {
		t.Errorf("preview missing before the prompt:\n%s", out)
	}
	assertNoLeftovers(t, env.modules, "")

	env.answer = true
	if _, e, code := env.run("greeter"); code != 0 {
		t.Fatalf("confirmed install: %d %s", code, e)
	}
}

func TestRegistryInstallSeveralRegistriesNeedsChoice(t *testing.T) {
	a := newRegServer(t, "https://a.example.com/r")
	b := newRegServer(t, "https://b.example.com/r")
	a.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo from-a\n"), "")
	b.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo from-b\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"alpha": a, "beta": b})

	_, errOut, code := env.run("greeter", "--yes")
	if code != 1 || !strings.Contains(errOut, "alpha") || !strings.Contains(errOut, "beta") || !strings.Contains(errOut, "--registry") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	assertNoLeftovers(t, env.modules, "")

	if _, e, code := env.run("greeter", "--yes", "--registry", "beta"); code != 0 {
		t.Fatalf("by name: %d %s", code, e)
	}
	data, _ := os.ReadFile(filepath.Join(env.modules, "greeter", "zsh.tmpl"))
	if string(data) != "echo from-b\n" {
		t.Errorf("wrong registry used: %q", data)
	}
	if _, e, code := env.run("greeter", "--yes", "--registry", "https://a.example.com/r"); code != 1 || !strings.Contains(e, "installed from") {
		t.Errorf("a different registry must not replace the folder: %d %s", code, e)
	}
}

func TestRegistryInstallUnknownModule(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "greeter", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	_, errOut, code := env.run("nothere", "--yes")
	if code != 1 || !strings.Contains(errOut, "no registry offers") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

func TestRegistryInstallManifestMustMatchIndex(t *testing.T) {
	s := newRegServer(t, regURL)
	s.add("greeter", "1.0.0", simpleArchive(t, "other", "1.0.0", "echo one\n"), "")
	env := setupRegistryTest(t, map[string]*regServer{"team": s})
	_, errOut, code := env.run("greeter", "--yes")
	if code != 1 || !strings.Contains(errOut, "declares id") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	assertNoLeftovers(t, env.modules, "")
}

// assertNoLeftovers fails when the modules folder holds anything besides the
// fixture modules and keep (temp folders from an aborted install).
func assertNoLeftovers(t *testing.T, modulesDir, keep string) {
	t.Helper()
	entries, err := os.ReadDir(modulesDir)
	if err != nil {
		t.Fatal(err)
	}
	fixtures := map[string]bool{"completion": true, "fzf": true, "modern-aliases": true, "zshonly": true, keep: true}
	for _, e := range entries {
		if !fixtures[e.Name()] {
			t.Errorf("unexpected entry in modules/: %s", e.Name())
		}
	}
}
