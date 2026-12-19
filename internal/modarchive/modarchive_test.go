package modarchive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name string
	typ  byte
	body string
	mode int64
	link string
	size int64 // header size override when non-zero
}

func reg(name, body string) entry {
	return entry{name: name, typ: tar.TypeReg, body: body, mode: 0o644}
}

func buildArchive(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: e.mode, Linkname: e.link, Size: int64(len(e.body))}
		if e.typ != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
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

func writeArchive(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.tar.gz")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

type fakeDownloader struct {
	data  []byte
	calls int
}

func (f *fakeDownloader) Download(_ string, dst io.Writer, _ int64) error {
	f.calls++
	_, err := dst.Write(f.data)
	return err
}

func TestExtractAccepted(t *testing.T) {
	data := buildArchive(t,
		entry{name: "./", typ: tar.TypeDir, mode: 0o755},
		reg("./manifest.toml", "id = \"x\""),
		reg("zsh.tmpl", "z"),
		entry{name: "hooks/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "hooks/check.sh", typ: tar.TypeReg, body: "#!/bin/sh", mode: 0o755},
		reg("hooks/data.txt", "d"),
	)
	tmp := t.TempDir()
	files, err := Extract(writeArchive(t, data), tmp)
	if err != nil {
		t.Fatal(err)
	}
	want := []File{
		{"hooks/check.sh", 9, true}, {"hooks/data.txt", 1, false},
		{"manifest.toml", 8, false}, {"zsh.tmpl", 1, false},
	}
	if len(files) != len(want) {
		t.Fatalf("files = %+v", files)
	}
	for i := range want {
		if files[i] != want[i] {
			t.Errorf("files[%d] = %+v, want %+v", i, files[i], want[i])
		}
	}
	for _, f := range files {
		st, err := os.Stat(filepath.Join(tmp, f.Name))
		if err != nil {
			t.Fatal(err)
		}
		wantMode := os.FileMode(0o644)
		if f.Executable {
			wantMode = 0o755
		}
		if st.Mode().Perm() != wantMode {
			t.Errorf("%s mode = %v, want %v", f.Name, st.Mode().Perm(), wantMode)
		}
	}
}

func TestExtractRejects(t *testing.T) {
	big := strings.Repeat("a", MaxFileBytes+1)
	half := strings.Repeat("a", MaxTotalBytes/2+1)
	many := []entry{}
	for i := 0; i <= MaxFiles; i++ {
		many = append(many, reg("f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".tmpl", "x"))
	}
	tests := []struct {
		name    string
		entries []entry
		want    error
	}{
		{"symlink", []entry{{name: "zsh.tmpl", typ: tar.TypeSymlink, link: "/etc/passwd"}}, ErrDisallowedEntry},
		{"hardlink", []entry{{name: "zsh.tmpl", typ: tar.TypeLink, link: "manifest.toml"}}, ErrDisallowedEntry},
		{"char device", []entry{{name: "zsh.tmpl", typ: tar.TypeChar}}, ErrDisallowedEntry},
		{"block device", []entry{{name: "zsh.tmpl", typ: tar.TypeBlock}}, ErrDisallowedEntry},
		{"fifo", []entry{{name: "zsh.tmpl", typ: tar.TypeFifo}}, ErrDisallowedEntry},
		{"absolute", []entry{reg("/etc/zsh.tmpl", "x")}, ErrDisallowedEntry},
		{"dotdot", []entry{reg("../zsh.tmpl", "x")}, ErrDisallowedEntry},
		{"dotdot inside", []entry{reg("hooks/../../x.tmpl", "x")}, ErrDisallowedEntry},
		{"dotdot cleaned away", []entry{reg("hooks/../zsh.tmpl", "x")}, ErrDisallowedEntry},
		{"backslash", []entry{reg("hooks\\x", "x")}, ErrDisallowedEntry},
		{"other name", []entry{reg("README.md", "x")}, ErrDisallowedEntry},
		{"bare suffix", []entry{reg(".tmpl", "x")}, ErrDisallowedEntry},
		{"nested tmpl", []entry{reg("sub/zsh.tmpl", "x")}, ErrDisallowedEntry},
		{"nested manifest dir", []entry{reg("sub/manifest.toml", "x")}, ErrDisallowedEntry},
		{"hooks nested deeper", []entry{reg("hooks/a/b.sh", "x")}, ErrDisallowedEntry},
		{"other directory", []entry{{name: "sub/", typ: tar.TypeDir, mode: 0o755}}, ErrDisallowedEntry},
		{"duplicate", []entry{reg("zsh.tmpl", "a"), reg("zsh.tmpl", "b")}, ErrDisallowedEntry},
		{"duplicate differing in case", []entry{reg("zsh.tmpl", "a"), reg("ZSH.tmpl", "b")}, ErrDisallowedEntry},
		{"file too large", []entry{reg("zsh.tmpl", big)}, ErrTooLarge},
		{"total too large", []entry{reg("zsh.tmpl", half), reg("bash.tmpl", half)}, ErrTooLarge},
		{"too many files", many, ErrTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tmp := filepath.Join(t.TempDir(), "new")
			if err := os.Mkdir(tmp, 0o755); err != nil {
				t.Fatal(err)
			}
			files, err := Extract(writeArchive(t, buildArchive(t, tc.entries...)), tmp)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if files != nil {
				t.Errorf("files = %v on error", files)
			}
			if _, statErr := os.Stat(tmp); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("temp folder still exists after error")
			}
		})
	}
}

func TestClassifyRejectsNUL(t *testing.T) {
	// tar.Writer cannot encode a NUL in a name, but a hand-made archive can.
	_, _, err := classify(&tar.Header{Name: "zsh\x00.tmpl", Typeflag: tar.TypeReg})
	if !errors.Is(err, ErrDisallowedEntry) {
		t.Fatalf("err = %v", err)
	}
}

func TestExtractRejectsOversizedArchiveAndNonGzip(t *testing.T) {
	p := writeArchive(t, make([]byte, MaxArchiveBytes+1))
	tmp := t.TempDir()
	if _, err := Extract(p, tmp); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversized: err = %v", err)
	}
	tmp = t.TempDir()
	if _, err := Extract(writeArchive(t, []byte("not gzip")), tmp); err == nil {
		t.Fatal("non-gzip accepted")
	}
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Error("temp folder left behind")
	}
}

func TestExtractRefusesNonEmptyFolder(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Extract(writeArchive(t, buildArchive(t, reg("zsh.tmpl", "x"))), tmp); err == nil {
		t.Fatal("non-empty folder accepted")
	}
}

func TestFetch(t *testing.T) {
	data := buildArchive(t, reg("zsh.tmpl", "x"))
	const reg1 = "https://Registry.example.com/index.toml"
	target := filepath.Join(t.TempDir(), "modules", "x")

	t.Run("ok", func(t *testing.T) {
		d := &fakeDownloader{data: data}
		p, err := Fetch(d, reg1, "https://registry.example.com:443/x-1.tar.gz", strings.ToUpper(sum(data)), target)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(p) != filepath.Dir(target) {
			t.Errorf("temp file %s not next to target", p)
		}
		got, _ := os.ReadFile(p)
		if !bytes.Equal(got, data) {
			t.Error("content differs")
		}
	})
	t.Run("checksum mismatch", func(t *testing.T) {
		d := &fakeDownloader{data: data}
		_, err := Fetch(d, reg1, "https://registry.example.com/x.tar.gz", sum([]byte("other")), target)
		if !errors.Is(err, ErrChecksum) {
			t.Fatalf("err = %v", err)
		}
		assertNoTemp(t, filepath.Dir(target), 1) // the file of the ok case
	})
	t.Run("bad checksum format", func(t *testing.T) {
		d := &fakeDownloader{data: data}
		if _, err := Fetch(d, reg1, "https://registry.example.com/x.tar.gz", "zz", target); err == nil {
			t.Fatal("accepted")
		}
		if d.calls != 0 {
			t.Error("downloaded before checking the digest format")
		}
	})
	for name, u := range map[string]string{
		"http":       "http://registry.example.com/x.tar.gz",
		"other host": "https://evil.example.net/x.tar.gz",
		"subdomain":  "https://a.registry.example.com/x.tar.gz",
		"other port": "https://registry.example.com:8443/x.tar.gz",
		"userinfo":   "https://u@registry.example.com/x.tar.gz",
		"file":       "file:///etc/passwd",
	} {
		t.Run("reject "+name, func(t *testing.T) {
			d := &fakeDownloader{data: data}
			_, err := Fetch(d, reg1, u, sum(data), target)
			if !errors.Is(err, ErrHost) {
				t.Fatalf("err = %v", err)
			}
			if d.calls != 0 {
				t.Error("downloader was called")
			}
		})
	}
	t.Run("http registry", func(t *testing.T) {
		_, err := Fetch(&fakeDownloader{}, "http://registry.example.com/", "https://registry.example.com/x", sum(data), target)
		if !errors.Is(err, ErrHost) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("too large", func(t *testing.T) {
		d := &fakeDownloader{data: make([]byte, MaxArchiveBytes+1)}
		_, err := Fetch(d, reg1, "https://registry.example.com/x.tar.gz", sum(d.data), target)
		if !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err = %v", err)
		}
		assertNoTemp(t, filepath.Dir(target), 1)
	})
}

func assertNoTemp(t *testing.T, dir string, allowed int) {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	if len(entries) > allowed {
		t.Errorf("leftover files in %s: %v", dir, entries)
	}
}

func TestHostDownloaderRedirects(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer other.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("hello"))
		case "/same":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/away":
			http.Redirect(w, r, other.URL+"/x", http.StatusFound)
		case "/big":
			_, _ = w.Write(make([]byte, 100))
		}
	}))
	defer srv.Close()

	d, err := NewHostDownloader(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	d.client = srv.Client()

	var buf bytes.Buffer
	if err := d.Download(srv.URL+"/same", &buf, 100); err != nil || buf.String() != "hello" {
		t.Fatalf("same-host redirect: %v %q", err, buf.String())
	}
	buf.Reset()
	if err := d.Download(srv.URL+"/away", &buf, 100); err == nil || !errors.Is(err, ErrHost) {
		t.Fatalf("cross-host redirect err = %v", err)
	}
	if buf.Len() != 0 {
		t.Error("data written from the other host")
	}
	if err := d.Download(srv.URL+"/big", &buf, 10); err == nil {
		t.Error("limit not enforced")
	}
	if err := d.Download(other.URL+"/x", &buf, 10); !errors.Is(err, ErrHost) {
		t.Errorf("direct other host err = %v", err)
	}
}

func TestInstall(t *testing.T) {
	newTemp := func(t *testing.T, target, content string) string {
		t.Helper()
		tmp, err := NewTempDir(target)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tmp, "manifest.toml"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return tmp
	}
	read := func(t *testing.T, target string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(target, "manifest.toml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	t.Run("fresh", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "mods", "x")
		if err := Install(newTemp(t, target, "new"), target); err != nil {
			t.Fatal(err)
		}
		if read(t, target) != "new" {
			t.Error("content")
		}
		assertNoTemp(t, filepath.Dir(target), 1)
	})
	t.Run("replace", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "mods", "x")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "manifest.toml"), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "stale.tmpl"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Install(newTemp(t, target, "new"), target); err != nil {
			t.Fatal(err)
		}
		if read(t, target) != "new" {
			t.Error("content")
		}
		if _, err := os.Stat(filepath.Join(target, "stale.tmpl")); err == nil {
			t.Error("stale file survived")
		}
		assertNoTemp(t, filepath.Dir(target), 1)
	})
	t.Run("failure keeps existing folder and removes temp", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "mods", "x")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(target, "manifest.toml"), []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		missing := filepath.Join(filepath.Dir(target), "does-not-exist")
		if err := Install(missing, target); err == nil {
			t.Fatal("expected error")
		}
		if read(t, target) != "old" {
			t.Error("existing folder changed")
		}
		assertNoTemp(t, filepath.Dir(target), 1)
	})
	t.Run("target is a file", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "x")
		if err := os.WriteFile(target, []byte("f"), 0o644); err != nil {
			t.Fatal(err)
		}
		tmp := newTemp(t, target, "new")
		if err := Install(tmp, target); err == nil {
			t.Fatal("expected error")
		}
		if b, _ := os.ReadFile(target); string(b) != "f" {
			t.Error("file changed")
		}
		if _, err := os.Stat(tmp); err == nil {
			t.Error("temp folder left behind")
		}
	})
}

func TestFetchExtractInstallEndToEnd(t *testing.T) {
	data := buildArchive(t, reg("manifest.toml", "id"), reg("zsh.tmpl", "z"))
	target := filepath.Join(t.TempDir(), "modules", "x")
	p, err := Fetch(&fakeDownloader{data: data}, "https://r.example/", "https://r.example/x.tar.gz", sum(data), target)
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := NewTempDir(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Extract(p, tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := Install(tmp, target); err != nil {
		t.Fatal(err)
	}
	assertNoTemp(t, filepath.Dir(target), 1)
	if _, err := os.Stat(filepath.Join(target, "zsh.tmpl")); err != nil {
		t.Fatal(err)
	}
}
