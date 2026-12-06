package lettering

import (
	"slices"
	"strings"
	"unicode"

	xfont "golang.org/x/image/font"
)

// noLineStart are the characters a line may not begin with (the basics of kinsoku): closing
// marks, the long-vowel mark, the middle dot, exclamation and question marks and small kana.
const noLineStart = "、。，．」』）】〕〉》ー・!?！？…‥ゃゅょっぁぃぅぇぉャュョッァィゥェォ"

// noLineEnd are the characters a line may not end with: opening marks.
const noLineEnd = "「『（【〔〈《("

// breakAfter are the characters after which a line reads best broken: the end of a clause.
const breakAfter = "、。，．！？!?」』）…"

// preferredBreakShare is how far into a line a clause end must be for the line to be broken
// there rather than at its last character: a break after 60% of the line keeps a word such as
// 屋上 or ずっと whole without leaving the line short.
const preferredBreakShare = 0.6

// isCJK reports whether a rune is set one character at a time (a line may break before it):
// kana, kanji and full-width punctuation.
func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) ||
		(r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF) || r == 'ー' || r == '…' || r == '‥'
}

// tokens splits text into the units a line may break between: a space, one CJK character,
// or a run of anything else (a Latin word with its punctuation stays whole).
func tokens(text string) []string {
	var out []string
	var word strings.Builder
	flush := func() {
		if word.Len() > 0 {
			out = append(out, word.String())
			word.Reset()
		}
	}
	for _, r := range text {
		switch {
		case r == ' ':
			flush()
			out = append(out, " ")
		case isCJK(r):
			flush()
			out = append(out, string(r))
		default:
			word.WriteRune(r)
		}
	}
	flush()
	return out
}

// wrap breaks text into lines no wider than maxWidth, keeping Latin words whole where they
// fit and honouring kinsoku. It returns false when not even one character fits.
func wrap(face xfont.Face, text string, maxWidth int) ([]string, bool) {
	if maxWidth <= 0 {
		return nil, false
	}
	queue := tokens(text)
	var lines [][]string
	var line []string
	width := func(parts []string) int { return measure(face, strings.Join(parts, "")) }

	for len(queue) > 0 {
		tok := queue[0]
		queue = queue[1:]
		if tok == " " && len(line) == 0 {
			continue // no line starts with a space
		}
		if width(append(line, tok)) <= maxWidth {
			line = append(line, tok)
			continue
		}
		if tok == " " {
			lines = append(lines, line)
			line = nil
			continue
		}
		if len(line) == 0 {
			// One token wider than the line: a long word is broken between its characters.
			runes := []rune(tok)
			if len(runes) == 1 {
				return nil, false
			}
			split := make([]string, len(runes))
			for i, r := range runes {
				split[i] = string(r)
			}
			queue = append(split, queue...)
			continue
		}
		// Break before tok, or earlier after a clause end near the line's end, so a short
		// word is not split across lines.
		next := []string{tok}
		if isCJK([]rune(tok)[0]) {
			for k := len(line) - 1; k >= 1 && float64(k+1) >= float64(len(line))*preferredBreakShare; k-- {
				if endsWithAny(line[k], breakAfter) {
					if k < len(line)-1 {
						next = append(slices.Clone(line[k+1:]), next...)
						line = line[:k+1]
					}
					break
				}
			}
		}
		// Kinsoku: a closing mark may not start the next line, and an opening mark may not
		// end this one, so characters move down with it.
		for len(line) > 1 && (startsWithAny(next[0], noLineStart) || endsWithAny(line[len(line)-1], noLineEnd)) {
			next = append([]string{line[len(line)-1]}, next...)
			line = line[:len(line)-1]
		}
		lines = append(lines, trimSpaces(line))
		line = nil
		queue = append(next, queue...)
	}
	if len(line) > 0 {
		lines = append(lines, trimSpaces(line))
	}

	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if s := strings.Join(l, ""); s != "" {
			if measure(face, s) > maxWidth {
				return nil, false
			}
			out = append(out, s)
		}
	}
	return out, len(out) > 0
}

// wrapBalanced wraps like wrap, then narrows the width as far as the line count allows, so the
// lines come out of similar length instead of a full line and a stray last character.
func wrapBalanced(face xfont.Face, text string, maxWidth int) ([]string, bool) {
	lines, ok := wrap(face, text, maxWidth)
	if !ok || len(lines) < 2 {
		return lines, ok
	}
	lo, hi := maxWidth/len(lines), maxWidth
	best := lines
	for lo < hi {
		mid := (lo + hi) / 2
		if got, ok := wrap(face, text, mid); ok && len(got) <= len(lines) {
			best, hi = got, mid
		} else {
			lo = mid + 1
		}
	}
	return best, true
}

func trimSpaces(parts []string) []string {
	for len(parts) > 0 && parts[len(parts)-1] == " " {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func startsWithAny(s, set string) bool {
	for _, r := range s {
		return strings.ContainsRune(set, r)
	}
	return false
}

func endsWithAny(s, set string) bool {
	runes := []rune(s)
	return len(runes) > 0 && strings.ContainsRune(set, runes[len(runes)-1])
}
