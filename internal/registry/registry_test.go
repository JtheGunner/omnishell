package registry_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JtheGunner/omnishell/internal/registry"
)

const registryURL = "https://registry.example.com/mods"

var testNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// fakeClient serves canned bodies by URL path and records the redirect-final
// URL as the response's request, like net/http does.
type fakeClient struct {
	files    map[string][]byte
	finalURL string // when set, the response claims this final URL
	status   int
}

func (f *fakeClient) Do(req *http.Request) (*http.Response, error) {
	body, ok := f.files[req.URL.Path]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	if f.status != 0 {
		status = f.status
	}
	final := req
	if f.finalURL != "" {
		r2 := req.Clone(req.Context())
		r2.URL, _ = r2.URL.Parse(f.finalURL)
		final = r2
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    final,
	}, nil
}

type fixture struct {
	pub       ed25519.PublicKey
	priv      ed25519.PrivateKey
	statePath string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{pub: pub, priv: priv, statePath: filepath.Join(t.TempDir(), registry.StateFileName)}
}

func indexText(seq int, expires string, modules string) string {
	return fmt.Sprintf("[index]\nsequence = %d\nexpires = %s\n%s", seq, expires, modules)
}

const goodModule = `
[[modules]]
id = "foo-bar"
version = "1.0.0"
archive = "foo-bar-1.0.0.tar.gz"
sha256 = "` + sha + `"
`

func (fx fixture) client(index string) *fakeClient {
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(fx.priv, []byte(index)))
	return &fakeClient{files: map[string][]byte{
		"/mods/index.toml":     []byte(index),
		"/mods/index.toml.sig": []byte(sig + "\n"),
	}}
}

func (fx fixture) fetch(c registry.HTTPClient) (registry.Index, error) {
	return registry.FetchIndex(context.Background(), c,
		registry.Source{URL: registryURL, Keys: []ed25519.PublicKey{fx.pub}}, fx.statePath, testNow)
}

func goodIndex(seq int) string {
	return indexText(seq, "2027-01-01T00:00:00Z", goodModule)
}

func TestFetchIndexAcceptsValidIndexAndRecordsSequence(t *testing.T) {
	fx := newFixture(t)
	idx, err := fx.fetch(fx.client(goodIndex(5)))
	if err != nil {
		t.Fatal(err)
	}
	if idx.Sequence != 5 || len(idx.Modules) != 1 {
		t.Fatalf("unexpected index %+v", idx)
	}
	if got := idx.Modules[0].ArchiveURL; got != "https://registry.example.com/mods/foo-bar-1.0.0.tar.gz" {
		t.Fatalf("archive url = %s", got)
	}
	st, err := registry.LoadState(fx.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if seq, ok := st.Sequence(registryURL); !ok || seq != 5 {
		t.Fatalf("stored sequence = %d, %v", seq, ok)
	}
}

func TestFetchIndexAcceptsAnyOnePinnedKey(t *testing.T) {
	fx := newFixture(t)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	_, err := registry.FetchIndex(context.Background(), fx.client(goodIndex(1)),
		registry.Source{URL: registryURL, Keys: []ed25519.PublicKey{other, fx.pub}}, fx.statePath, testNow)
	if err != nil {
		t.Fatal(err)
	}
}

func TestFetchIndexRejects(t *testing.T) {
	past := "2026-06-01T00:00:00Z"
	future := "2027-01-01T00:00:00Z"
	tests := []struct {
		name  string
		index string
		want  error
	}{
		{"expired", indexText(1, past, goodModule), registry.ErrExpired},
		{"expires exactly now", indexText(1, "2026-12-01T12:00:00Z", goodModule), registry.ErrExpired},
		{"zero sequence", indexText(0, future, goodModule), registry.ErrIndex},
		{"bad id", indexText(1, future, strings.Replace(goodModule, "foo-bar\"", "../evil\"", 1)), registry.ErrIndex},
		{"uppercase id", indexText(1, future, strings.Replace(goodModule, "foo-bar\"", "Foo\"", 1)), registry.ErrIndex},
		{"version with newline", indexText(1, future, strings.Replace(goodModule, `version = "1.0.0"`, `version = "1.0\n[y/N] y"`, 1)), registry.ErrVersion},
		{"version with escape", indexText(1, future, strings.Replace(goodModule, `version = "1.0.0"`, `version = "1.0\u001b[2J"`, 1)), registry.ErrVersion},
		{"version with space", indexText(1, future, strings.Replace(goodModule, `version = "1.0.0"`, `version = "1.0 0"`, 1)), registry.ErrVersion},
		{"version starting with dot", indexText(1, future, strings.Replace(goodModule, `version = "1.0.0"`, `version = ".1"`, 1)), registry.ErrVersion},
		{"version too long", indexText(1, future, strings.Replace(goodModule, `version = "1.0.0"`, `version = "`+strings.Repeat("1", 65)+`"`, 1)), registry.ErrVersion},
		{"bad sha", indexText(1, future, strings.Replace(goodModule, sha, "ABC", 1)), registry.ErrIndex},
		{"duplicate id and version", indexText(1, future, goodModule+goodModule), registry.ErrIndex},
		{"absolute archive url", indexText(1, future, strings.Replace(goodModule, "foo-bar-1.0.0.tar.gz", "https://evil.example.com/a.tgz", 1)), registry.ErrIndex},
		{"scheme-relative archive", indexText(1, future, strings.Replace(goodModule, "foo-bar-1.0.0.tar.gz", "//evil.example.com/a.tgz", 1)), registry.ErrIndex},
		{"http archive", indexText(1, future, strings.Replace(goodModule, "foo-bar-1.0.0.tar.gz", "http://registry.example.com/a.tgz", 1)), registry.ErrIndex},
		{"dotdot archive", indexText(1, future, strings.Replace(goodModule, "foo-bar-1.0.0.tar.gz", "../a.tgz", 1)), registry.ErrIndex},
		{"empty archive", indexText(1, future, strings.Replace(goodModule, "foo-bar-1.0.0.tar.gz", "", 1)), registry.ErrIndex},
		{"unknown key", indexText(1, future, goodModule+"extra = 1\n"), registry.ErrIndex},
		{"missing expires", "[index]\nsequence = 1\n", registry.ErrIndex},
		{"invalid toml", "[index\n", registry.ErrIndex},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFixture(t)
			_, err := fx.fetch(fx.client(tc.index))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if _, statErr := os.Stat(fx.statePath); !os.IsNotExist(statErr) {
				t.Fatalf("state file written for a rejected index: %v", statErr)
			}
		})
	}
}

func TestFetchIndexRejectsSignatureProblems(t *testing.T) {
	fx := newFixture(t)
	good := fx.client(goodIndex(1))

	t.Run("missing signature", func(t *testing.T) {
		c := &fakeClient{files: map[string][]byte{"/mods/index.toml": good.files["/mods/index.toml"]}}
		if _, err := fx.fetch(c); !errors.Is(err, registry.ErrFetch) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("wrong key", func(t *testing.T) {
		other, _, _ := ed25519.GenerateKey(rand.Reader)
		_, err := registry.FetchIndex(context.Background(), good,
			registry.Source{URL: registryURL, Keys: []ed25519.PublicKey{other}}, fx.statePath, testNow)
		if !errors.Is(err, registry.ErrSignature) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("tampered index", func(t *testing.T) {
		c := fx.client(goodIndex(1))
		c.files["/mods/index.toml"] = []byte(goodIndex(2))
		if _, err := fx.fetch(c); !errors.Is(err, registry.ErrSignature) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("garbage signature", func(t *testing.T) {
		c := fx.client(goodIndex(1))
		c.files["/mods/index.toml.sig"] = []byte("not base64 !!")
		if _, err := fx.fetch(c); !errors.Is(err, registry.ErrSignature) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("short signature", func(t *testing.T) {
		c := fx.client(goodIndex(1))
		c.files["/mods/index.toml.sig"] = []byte(base64.StdEncoding.EncodeToString([]byte("short")))
		if _, err := fx.fetch(c); !errors.Is(err, registry.ErrSignature) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("signature checked before parsing", func(t *testing.T) {
		c := &fakeClient{files: map[string][]byte{
			"/mods/index.toml":     []byte("[index\n"),
			"/mods/index.toml.sig": []byte(base64.StdEncoding.EncodeToString(make([]byte, 64))),
		}}
		if _, err := fx.fetch(c); !errors.Is(err, registry.ErrSignature) {
			t.Fatalf("err = %v, want signature error before parse error", err)
		}
	})
	if _, err := os.Stat(fx.statePath); !os.IsNotExist(err) {
		t.Fatalf("state file written: %v", err)
	}
}

func TestFetchIndexSequenceProtection(t *testing.T) {
	fx := newFixture(t)
	if _, err := fx.fetch(fx.client(goodIndex(7))); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.fetch(fx.client(goodIndex(6))); !errors.Is(err, registry.ErrStale) {
		t.Fatalf("lower sequence: err = %v", err)
	}
	if _, err := fx.fetch(fx.client(goodIndex(7))); err != nil {
		t.Fatalf("equal sequence must be accepted: %v", err)
	}
	if _, err := fx.fetch(fx.client(goodIndex(9))); err != nil {
		t.Fatal(err)
	}
	st, _ := registry.LoadState(fx.statePath)
	if seq, _ := st.Sequence(registryURL); seq != 9 {
		t.Fatalf("stored sequence = %d, want 9", seq)
	}
}

// bumpingClient writes a higher sequence into the state file while the index
// is being downloaded, like a concurrent run that finished first.
type bumpingClient struct {
	*fakeClient
	statePath string
	bumped    bool
}

func (b *bumpingClient) Do(req *http.Request) (*http.Response, error) {
	if !b.bumped && strings.HasSuffix(req.URL.Path, "index.toml.sig") {
		b.bumped = true
		data := "{\"version\":1,\"registries\":{\"" + registryURL + "\":{\"sequence\":7}}}"
		if err := os.WriteFile(b.statePath, []byte(data), 0o600); err != nil {
			return nil, err
		}
	}
	return b.fakeClient.Do(req)
}

func TestFetchIndexConcurrentRunCannotLowerStoredSequence(t *testing.T) {
	fx := newFixture(t)
	if _, err := fx.fetch(fx.client(goodIndex(5))); err != nil {
		t.Fatal(err)
	}
	// This run loaded sequence 5 up front and fetches index 6; meanwhile
	// another run stores 7. Saving 6 would re-open the replay window.
	c := &bumpingClient{fakeClient: fx.client(goodIndex(6)), statePath: fx.statePath}
	if _, err := fx.fetch(c); !errors.Is(err, registry.ErrStale) {
		t.Fatalf("err = %v, want ErrStale", err)
	}
	st, err := registry.LoadState(fx.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if seq, _ := st.Sequence(registryURL); seq != 7 {
		t.Fatalf("stored sequence = %d, want 7", seq)
	}
}

func TestFetchIndexKeepsOtherRegistriesInState(t *testing.T) {
	fx := newFixture(t)
	if err := os.WriteFile(fx.statePath, []byte(`{"version":1,"registries":{"https://other.example.com":{"sequence":3}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.fetch(fx.client(goodIndex(1))); err != nil {
		t.Fatal(err)
	}
	st, _ := registry.LoadState(fx.statePath)
	if seq, ok := st.Sequence("https://other.example.com"); !ok || seq != 3 {
		t.Fatalf("other registry entry lost: %d %v", seq, ok)
	}
}

func TestFetchIndexUnreadableStateAborts(t *testing.T) {
	cases := map[string]string{
		"invalid json":    "{not json",
		"empty file":      "",
		"wrong version":   `{"version":2,"registries":{}}`,
		"unknown field":   `{"version":1,"registries":{},"x":1}`,
		"negative":        `{"version":1,"registries":{"u":{"sequence":-1}}}`,
		"trailing data":   `{"version":1,"registries":{}} {}`,
		"wrong type":      `{"version":1,"registries":{"u":{"sequence":"1"}}}`,
		"registries list": `{"version":1,"registries":[]}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			if err := os.WriteFile(fx.statePath, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := fx.fetch(fx.client(goodIndex(1)))
			if !errors.Is(err, registry.ErrState) {
				t.Fatalf("err = %v, want ErrState", err)
			}
			after, _ := os.ReadFile(fx.statePath)
			if string(after) != content {
				t.Fatalf("unreadable state file was overwritten: %q", after)
			}
		})
	}
}

func TestFetchIndexUnreadableStateIsNotEmpty(t *testing.T) {
	fx := newFixture(t)
	// A directory where the file should be: read fails with something other than not-exist.
	if err := os.MkdirAll(fx.statePath, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.fetch(fx.client(goodIndex(1))); !errors.Is(err, registry.ErrState) {
		t.Fatalf("err = %v, want ErrState", err)
	}
}

func TestFetchIndexRefusesOffHostFinalURL(t *testing.T) {
	fx := newFixture(t)
	c := fx.client(goodIndex(1))
	c.finalURL = "https://evil.example.com/mods/index.toml"
	if _, err := fx.fetch(c); !errors.Is(err, registry.ErrFetch) {
		t.Fatalf("err = %v", err)
	}
	c.finalURL = "http://registry.example.com/mods/index.toml"
	if _, err := fx.fetch(c); !errors.Is(err, registry.ErrFetch) {
		t.Fatalf("http downgrade: err = %v", err)
	}
}

func TestFetchIndexHTTPErrorAndSizeLimits(t *testing.T) {
	fx := newFixture(t)
	c := fx.client(goodIndex(1))
	c.status = http.StatusInternalServerError
	if _, err := fx.fetch(c); !errors.Is(err, registry.ErrFetch) {
		t.Fatalf("status: err = %v", err)
	}
	c = fx.client(goodIndex(1))
	c.files["/mods/index.toml"] = bytes.Repeat([]byte("#"), 2<<20)
	if _, err := fx.fetch(c); !errors.Is(err, registry.ErrFetch) {
		t.Fatalf("oversized index: err = %v", err)
	}
}

func TestFetchIndexRejectsNonHTTPSRegistryURL(t *testing.T) {
	fx := newFixture(t)
	_, err := registry.FetchIndex(context.Background(), fx.client(goodIndex(1)),
		registry.Source{URL: "http://registry.example.com/mods", Keys: []ed25519.PublicKey{fx.pub}}, fx.statePath, testNow)
	if !errors.Is(err, registry.ErrFetch) {
		t.Fatalf("err = %v", err)
	}
}

func TestFetchIndexOverTLSServerWithSameHostRedirect(t *testing.T) {
	fx := newFixture(t)
	index := goodIndex(1)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(fx.priv, []byte(index)))
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/index.toml", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/real/index.toml", http.StatusFound)
	})
	mux.HandleFunc("/real/index.toml", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, index) })
	mux.HandleFunc("/mods/index.toml.sig", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, sig) })
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()

	client := srv.Client()
	client.CheckRedirect = registry.NewHTTPClient(time.Second).CheckRedirect
	idx, err := registry.FetchIndex(context.Background(), client,
		registry.Source{URL: srv.URL + "/mods", Keys: []ed25519.PublicKey{fx.pub}}, fx.statePath, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(idx.Modules[0].ArchiveURL, srv.URL+"/mods/") {
		t.Fatalf("archive url = %s", idx.Modules[0].ArchiveURL)
	}
}

func TestRedirectToOtherHostIsRefused(t *testing.T) {
	fx := newFixture(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/mods/index.toml", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.com/index.toml", http.StatusFound)
	})
	srv := httptest.NewTLSServer(mux)
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = registry.NewHTTPClient(time.Second).CheckRedirect
	_, err := registry.FetchIndex(context.Background(), client,
		registry.Source{URL: srv.URL + "/mods", Keys: []ed25519.PublicKey{fx.pub}}, fx.statePath, testNow)
	if !errors.Is(err, registry.ErrFetch) {
		t.Fatalf("err = %v", err)
	}
}
