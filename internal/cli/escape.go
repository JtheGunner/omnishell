package cli

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// invisibleRanges holds the Default_Ignorable_Code_Point characters and the
// look-alike blanks that are not already caught by the graphic check below.
var invisibleRanges = []struct{ lo, hi rune }{
	{0x00AD, 0x00AD}, {0x034F, 0x034F}, {0x061C, 0x061C},
	{0x115F, 0x1160}, {0x17B4, 0x17B5}, {0x180B, 0x180F},
	{0x200B, 0x200F}, {0x202A, 0x202E}, {0x2060, 0x206F},
	{0x2800, 0x2800}, {0x3164, 0x3164}, {0xFE00, 0xFE0F},
	{0xFEFF, 0xFEFF}, {0xFFA0, 0xFFA0}, {0xFFF0, 0xFFF8},
	{0x1BCA0, 0x1BCA3}, {0x1D173, 0x1D17A}, {0xE0000, 0xE0FFF},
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
	// Not graphic: controls, format characters, unassigned code points,
	// private use, surrogates and line or paragraph separators.
	if !unicode.IsGraphic(r) || unicode.Is(unicode.Zs, r) {
		return true
	}
	for _, rg := range invisibleRanges {
		if r >= rg.lo && r <= rg.hi {
			return true
		}
	}
	return false
}
