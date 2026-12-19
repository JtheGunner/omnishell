package modarchive

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/JtheGunner/omnishell/internal/pkgmgr"
)

// HostDownloader downloads over HTTPS and only from one host. A redirect to any
// other host, or to a plain-http URL, is rejected.
type HostDownloader struct {
	host   string
	client *http.Client
}

// NewHostDownloader returns a downloader bound to the host of registryURL.
func NewHostDownloader(registryURL string) (*HostDownloader, error) {
	host, err := registryHost(registryURL)
	if err != nil {
		return nil, err
	}
	return &HostDownloader{host: host, client: &http.Client{Timeout: 5 * time.Minute}}, nil
}

// Download implements pkgmgr.Downloader.
func (d *HostDownloader) Download(rawURL string, dst io.Writer, limit int64) error {
	if err := checkURL(rawURL, d.host); err != nil {
		return err
	}
	client := *d.client
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := checkURL(req.URL.String(), d.host); err != nil {
			return err
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	resp, err := client.Get(rawURL)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	n, err := io.Copy(dst, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return fmt.Errorf("download exceeds the %d byte limit", limit)
	}
	return nil
}

// hostOf returns the lowercase host[:port] of u, with the default https port
// dropped.
func hostOf(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if port := u.Port(); port != "" && port != "443" {
		return host + ":" + port
	}
	return host
}

func registryHost(registryURL string) (string, error) {
	u, err := url.Parse(registryURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return "", fmt.Errorf("%w: registry url %q", ErrHost, registryURL)
	}
	return hostOf(u), nil
}

// checkURL requires an https URL without credentials on wantHost.
func checkURL(rawURL, wantHost string) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return fmt.Errorf("%w: %q", ErrHost, rawURL)
	}
	if got := hostOf(u); got != wantHost {
		return fmt.Errorf("%w: host %q, registry host %q", ErrHost, got, wantHost)
	}
	return nil
}

// countingWriter counts the bytes written through it.
type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// Fetch downloads archiveURL into a temp file in the parent folder of target
// and checks its SHA-256 (hex, case-insensitive) before returning the file's
// path. archiveURL must be an https URL on the host of registryURL. d may be
// nil, which uses a HostDownloader bound to that host; an injected downloader
// still gets the URL pre-check. On any error the temp file is removed. On
// success the caller removes the file once it has been extracted.
func Fetch(d pkgmgr.Downloader, registryURL, archiveURL, wantSHA256, target string) (string, error) {
	host, err := registryHost(registryURL)
	if err != nil {
		return "", err
	}
	if err := checkURL(archiveURL, host); err != nil {
		return "", err
	}
	want, err := hex.DecodeString(wantSHA256)
	if err != nil || len(want) != sha256.Size {
		return "", fmt.Errorf("expected checksum %q is not a SHA-256 hex digest", wantSHA256)
	}
	if d == nil {
		if d, err = NewHostDownloader(registryURL); err != nil {
			return "", err
		}
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(parent, "."+filepath.Base(target)+".archive-*")
	if err != nil {
		return "", err
	}
	path := f.Name()
	fail := func(err error) (string, error) {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}

	hash := sha256.New()
	counter := &countingWriter{w: io.MultiWriter(f, hash)}
	dlErr := d.Download(archiveURL, counter, MaxArchiveBytes)
	if counter.n > MaxArchiveBytes {
		return fail(fmt.Errorf("%w: archive is larger than %d bytes", ErrTooLarge, MaxArchiveBytes))
	}
	if dlErr != nil {
		return fail(fmt.Errorf("download %s: %w", archiveURL, dlErr))
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	if got := hash.Sum(nil); !bytes.Equal(got, want) {
		_ = os.Remove(path)
		return "", fmt.Errorf("%w: got %s, want %s", ErrChecksum, hex.EncodeToString(got), hex.EncodeToString(want))
	}
	return path, nil
}
