package modarchive

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
)

// Install puts the extracted folder tmpDir in place as target by rename. An
// existing target is first renamed aside, restored if the swap fails and
// deleted only after it succeeded. tmpDir should come from NewTempDir (same
// file system as target). On error the existing target is unchanged and tmpDir
// is removed. Only tmpDir and the aside folder are ever deleted, never target.
func Install(tmpDir, target string) error {
	if err := install(tmpDir, target); err != nil {
		if !errors.Is(err, ErrLeftover) {
			_ = os.RemoveAll(tmpDir)
		}
		return err
	}
	return nil
}

func install(tmpDir, target string) error {
	st, err := os.Lstat(target)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return os.Rename(tmpDir, target)
	case err != nil:
		return err
	case !st.IsDir():
		return fmt.Errorf("%s exists and is not a folder", target)
	}

	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	aside := target + ".old-" + hex.EncodeToString(b[:])
	if err := os.Rename(target, aside); err != nil {
		return err
	}
	if err := os.Rename(tmpDir, target); err != nil {
		if rerr := os.Rename(aside, target); rerr != nil {
			return fmt.Errorf("install %s: %w (restoring the previous folder from %s also failed: %v)", target, err, aside, rerr)
		}
		return err
	}
	if err := os.RemoveAll(aside); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrLeftover, aside, err)
	}
	return nil
}
