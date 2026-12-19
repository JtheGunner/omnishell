package modarchive

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// File describes one extracted file.
type File struct {
	// Name is the slash-separated path relative to the module folder.
	Name string
	// Size is the unpacked size in bytes.
	Size int64
	// Executable is true for a hook file that carries the owner-execute bit.
	Executable bool
}

// NewTempDir creates an empty temp folder next to target, on the same file
// system, so Install can put it in place by rename.
func NewTempDir(target string) (string, error) {
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(parent, "."+filepath.Base(target)+".new-")
}

// Extract unpacks the .tar.gz at archivePath into tmpDir, which must be an
// existing empty folder (see NewTempDir). It returns the extracted files sorted
// by name. On any error tmpDir is removed with everything in it.
func Extract(archivePath, tmpDir string) ([]File, error) {
	files, err := extract(archivePath, tmpDir)
	if err != nil {
		_ = os.RemoveAll(tmpDir)
		return nil, err
	}
	return files, nil
}

func extract(archivePath, tmpDir string) ([]File, error) {
	st, err := os.Stat(archivePath)
	if err != nil {
		return nil, err
	}
	if st.Size() > MaxArchiveBytes {
		return nil, fmt.Errorf("%w: archive is larger than %d bytes", ErrTooLarge, MaxArchiveBytes)
	}
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return nil, err
	}
	if len(entries) != 0 {
		return nil, fmt.Errorf("extraction folder %s is not empty", tmpDir)
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("archive is not a gzip file: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(io.LimitReader(gz, maxStreamBytes))

	var (
		files   []File
		seen    = map[string]bool{}
		total   int64
		entryNo int
	)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read archive: %w", err)
		}
		if entryNo++; entryNo > maxEntries {
			return nil, fmt.Errorf("%w: more than %d entries", ErrTooLarge, maxEntries)
		}
		name, skip, err := classify(hdr)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(name)
		if seen[key] {
			return nil, fmt.Errorf("%w: duplicate entry %q", ErrDisallowedEntry, hdr.Name)
		}
		seen[key] = true
		if skip {
			continue
		}
		if len(files) >= MaxFiles {
			return nil, fmt.Errorf("%w: more than %d files", ErrTooLarge, MaxFiles)
		}
		if hdr.Size > MaxFileBytes || total+hdr.Size > MaxTotalBytes {
			return nil, fmt.Errorf("%w: %q", ErrTooLarge, hdr.Name)
		}
		executable := strings.HasPrefix(name, "hooks/") && hdr.Mode&0o100 != 0
		n, err := writeFile(tmpDir, name, tr, executable)
		if err != nil {
			return nil, err
		}
		total += n
		files = append(files, File{Name: name, Size: n, Executable: executable})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, nil
}

// classify validates one entry. It returns the cleaned name, and skip=true for
// the tolerated directory entries (root and hooks/), which are not extracted.
func classify(hdr *tar.Header) (name string, skip bool, err error) {
	bad := func(why string) (string, bool, error) {
		return "", false, fmt.Errorf("%w: %q: %s", ErrDisallowedEntry, hdr.Name, why)
	}
	raw := hdr.Name
	if raw == "" || strings.ContainsAny(raw, "\x00\\") {
		return bad("invalid name")
	}
	if strings.HasPrefix(raw, "/") {
		return bad("absolute path")
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return bad("path escapes the module folder")
		}
	}
	name = path.Clean(raw)
	switch hdr.Typeflag {
	case tar.TypeDir:
		if name == "." || name == "hooks" {
			return name, true, nil
		}
		return bad("directory not allowed")
	case tar.TypeReg:
	default:
		return bad(fmt.Sprintf("entry type %q not allowed", string(hdr.Typeflag)))
	}
	dir, base := path.Split(name)
	switch dir {
	case "":
		if base == "manifest.toml" || (strings.HasSuffix(base, ".tmpl") && len(base) > len(".tmpl")) {
			return name, false, nil
		}
	case "hooks/":
		if base != "" {
			return name, false, nil
		}
	}
	return bad("file not allowed here")
}

// writeFile writes at most MaxFileBytes from r to dir/name and fails if r holds
// more than that, whatever the header claimed.
func writeFile(dir, name string, r io.Reader, executable bool) (int64, error) {
	full := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return 0, err
	}
	mode := os.FileMode(0o644)
	if executable {
		mode = 0o755
	}
	out, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(r, MaxFileBytes+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, fmt.Errorf("write %s: %w", name, err)
	}
	if n > MaxFileBytes {
		return 0, fmt.Errorf("%w: %q", ErrTooLarge, name)
	}
	if err := os.Chmod(full, mode); err != nil { // not subject to the umask
		return 0, err
	}
	return n, nil
}
