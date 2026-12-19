package module

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
)

// RegistryFolderChanges compares a registry module's folder (fsys, rooted at it) with the per-file
// hashes and executable bits recorded at install time. It returns one sorted
// line per difference: changed, missing and additional files and a changed
// execute permission. The record itself is not an additional file. It reads
// only the module folder and needs no network.
func RegistryFolderChanges(fsys fs.FS, meta RegistryMeta) []string {
	var changes []string
	recorded := make(map[string]RegistryFile, len(meta.Files))
	for _, f := range meta.Files {
		recorded[f.Path] = f
	}

	present := map[string]bool{}
	walkErr := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || p == RegistryMetaFile {
			return nil
		}
		present[p] = true
		rec, ok := recorded[p]
		if !ok {
			changes = append(changes, "additional file "+p)
			return nil
		}
		data, rerr := fs.ReadFile(fsys, p)
		if rerr != nil {
			changes = append(changes, fmt.Sprintf("unreadable file %s (%v)", p, rerr))
			return nil
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != rec.SHA256 {
			changes = append(changes, "changed file "+p)
		}
		if info, serr := fs.Stat(fsys, p); serr == nil {
			if exec := info.Mode().Perm()&0o111 != 0; exec != rec.Executable {
				changes = append(changes, fmt.Sprintf("execute permission of %s changed (recorded %t, found %t)", p, rec.Executable, exec))
			}
		}
		return nil
	})
	if walkErr != nil {
		changes = append(changes, fmt.Sprintf("module folder could not be read (%v)", walkErr))
	}

	for p := range recorded {
		if !present[p] {
			changes = append(changes, "missing file "+p)
		}
	}
	sort.Strings(changes)
	return changes
}
