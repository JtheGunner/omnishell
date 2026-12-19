package cli

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// invisibleRunes are code points that render as nothing (or as a blank that
// looks like something else) without being in the Unicode categories Cc, Cf,
// Zs, Zl, Zp or Co: filler characters and the Braille blank.
var invisibleRunes = map[rune]bool{
	0x115F: true, 0x1160: true, 0x17B4: true, 0x17B5: true,
	0x2800: true, 0x3164: true, 0xFFA0: true,
}

// Escape makes every character of text that could hide or disguise code
// visible. Control characters other than newline and tab, invisible and
// bidirectional-control Unicode characters, unusual spaces and bytes that are
// not valid UTF-8 are replaced by an escape such as \x1b, \u202e or
// \U000e0001. It returns the escaped text and how many characters were
// replaced. Newline, tab, the plain space and all other characters stay as they
// are; a backslash is not escaped, so the count is what tells a real escape
// from literal text.
func Escape(text string) (escaped string, count int) {
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == utf8.RuneError && size <= 1:
			fmt.Fprintf(&b, "\\x%02x", text[i])
			count++
		case needsEscape(r):
			switch {
			case r < 0x80:
				fmt.Fprintf(&b, "\\x%02x", r)
			case r <= 0xFFFF:
				fmt.Fprintf(&b, "\\u%04x", r)
			default:
				fmt.Fprintf(&b, "\\U%08x", r)
			}
			count++
		default:
			b.WriteString(text[i : i+size])
		}
		i += size
	}
	return b.String(), count
}

func needsEscape(r rune) bool {
	if r == '\n' || r == '\t' || r == ' ' {
		return false
	}
	if unicode.IsControl(r) || invisibleRunes[r] {
		return true
	}
	if (r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0100 && r <= 0xE01EF) {
		return true // variation selectors
	}
	return unicode.In(r, unicode.Cf, unicode.Zs, unicode.Zl, unicode.Zp, unicode.Co)
}
