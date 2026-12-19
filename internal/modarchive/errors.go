// Package modarchive loads a module archive from a registry and puts it in the
// module folder only if it is unchanged and holds only allowed files.
//
// The work is split into three separately callable steps so a preview can show
// the extracted files before anything is installed: Fetch downloads the archive
// and checks its SHA-256, Extract unpacks it into a temp folder, Install swaps
// that folder in place of the target.
package modarchive

import "errors"

// Sentinel errors, matchable with errors.Is.
var (
	// ErrChecksum means the archive's SHA-256 differs from the expected one.
	ErrChecksum = errors.New("archive checksum mismatch")
	// ErrDisallowedEntry means the archive holds an entry that is not allowed:
	// wrong type, unsafe name, unexpected location or a duplicate.
	ErrDisallowedEntry = errors.New("disallowed archive entry")
	// ErrTooLarge means the archive, a file or the whole content exceeds a limit.
	ErrTooLarge = errors.New("archive exceeds a size limit")
	// ErrHost means a URL is not https or not on the registry host.
	ErrHost = errors.New("url is not an https url on the registry host")
	// ErrLeftover means the new folder is in place but the replaced old folder
	// could not be removed.
	ErrLeftover = errors.New("installed, but the previous folder could not be removed")
)

// Fixed limits. They are constants on purpose: a registry cannot raise them.
const (
	// MaxFiles is the largest number of files an archive may hold.
	MaxFiles = 64
	// MaxFileBytes is the largest size of one unpacked file.
	MaxFileBytes = 1 << 20
	// MaxTotalBytes is the largest total size of all unpacked files.
	MaxTotalBytes = 1 << 20
	// MaxArchiveBytes is the largest size of the downloaded archive.
	MaxArchiveBytes = 4 << 20

	// maxEntries bounds all tar entries, directories included.
	maxEntries = 4 * MaxFiles
	// maxStreamBytes bounds the decompressed tar stream (headers and padding
	// included), so a compression bomb of empty entries cannot run long.
	maxStreamBytes = 4 * MaxTotalBytes
)
