// SPDX-License-Identifier: Unlicense OR MIT

package text

// ccdesk: color emoji. The font map's fallback doesn't reach a color emoji font
// unless a typeface names it, and naming it would also draw symbols such as ⚙
// as pictures and take spaces from it, which are as wide as an emoji there.

import (
	"slices"
	"unicode"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/fontscan"
	"github.com/go-text/typesetting/shaping"
)

// emojiFamilies are the color emoji fonts looked for, best first.
var emojiFamilies = []string{"Noto Color Emoji", "Twitter Color Emoji", "Twemoji", "JoyPixels"}

// emojiTable has the characters shown as emoji by default (Unicode's
// Emoji_Presentation), and all of the pictograph blocks.
var emojiTable = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x20e3, 0x20e3, 1}, // keycap, see joinKeycaps
		{0x231a, 0x231b, 1}, {0x23e9, 0x23ec, 1}, {0x23f0, 0x23f0, 1}, {0x23f3, 0x23f3, 1},
		{0x25fd, 0x25fe, 1}, {0x2614, 0x2615, 1}, {0x2648, 0x2653, 1}, {0x267f, 0x267f, 1},
		{0x2693, 0x2693, 1}, {0x26a1, 0x26a1, 1}, {0x26aa, 0x26ab, 1}, {0x26bd, 0x26be, 1},
		{0x26c4, 0x26c5, 1}, {0x26ce, 0x26ce, 1}, {0x26d4, 0x26d4, 1}, {0x26ea, 0x26ea, 1},
		{0x26f2, 0x26f3, 1}, {0x26f5, 0x26f5, 1}, {0x26fa, 0x26fa, 1}, {0x26fd, 0x26fd, 1},
		{0x2705, 0x2705, 1}, {0x270a, 0x270b, 1}, {0x2728, 0x2728, 1}, {0x274c, 0x274c, 1},
		{0x274e, 0x274e, 1}, {0x2753, 0x2755, 1}, {0x2757, 0x2757, 1}, {0x2795, 0x2797, 1},
		{0x27b0, 0x27b0, 1}, {0x27bf, 0x27bf, 1}, {0x2b1b, 0x2b1c, 1}, {0x2b50, 0x2b50, 1},
		{0x2b55, 0x2b55, 1},
	},
	R32: []unicode.Range32{{0x1f000, 0x1faff, 1}},
}

// emojiFace is the color emoji font's face, looked up the first time it's
// needed; nil if there's none.
func (s *shaperImpl) emojiFace() *font.Face {
	if s.emojiLooked {
		return s.emoji
	}
	s.emojiLooked = true
	defer s.fontMap.SetQuery(s.query)
	for _, family := range emojiFamilies {
		if _, ok := s.fontMap.FindSystemFont(family); !ok {
			continue
		}
		s.fontMap.SetQuery(fontscan.Query{Families: []string{family}})
		if face := s.fontMap.ResolveFace('😀'); hasGlyph(face, '😀') {
			s.emoji = face
			break
		}
	}
	return s.emoji
}

func hasGlyph(face *font.Face, r rune) bool {
	if face == nil {
		return false
	}
	_, ok := face.NominalGlyph(r)
	return ok
}

// resolveFace is the font map's choice for r, or the color emoji font for an
// emoji and for anything else that only it has.
func (s *shaperImpl) resolveFace(r rune) *font.Face {
	if unicode.Is(emojiTable, r) {
		if e := s.emojiFace(); hasGlyph(e, r) {
			return e
		}
	}
	face := s.fontMap.ResolveFace(r)
	if !hasGlyph(face, r) {
		if e := s.emojiFace(); hasGlyph(e, r) {
			return e
		}
	}
	return face
}

// joinKeycaps moves the digit of a keycap emoji (1️⃣: digit, variation selector,
// U+20E3) into the emoji run that starts with its U+20E3.
func (s *shaperImpl) joinKeycaps(inputs []shaping.Input) []shaping.Input {
	for i := 1; i < len(inputs); i++ {
		prev, in := &inputs[i-1], &inputs[i]
		if s.emoji == nil || in.Face != s.emoji || prev.RunEnd != in.RunStart || in.Text[in.RunStart] != '\u20e3' {
			continue
		}
		start := in.RunStart - 1
		if start > prev.RunStart && in.Text[start] == '\ufe0f' {
			start--
		}
		if r := in.Text[start]; start < prev.RunStart || !(r >= '0' && r <= '9' || r == '#' || r == '*') {
			continue
		}
		prev.RunEnd, in.RunStart = start, start
	}
	return slices.DeleteFunc(inputs, func(in shaping.Input) bool { return in.RunStart == in.RunEnd && len(inputs) > 1 })
}

// splitEmojiSpaces gives the spaces in emoji runs the text's own font.
func (s *shaperImpl) splitEmojiSpaces(inputs []shaping.Input) []shaping.Input {
	isSpace := func(r rune) bool { return r == ' ' || r == '\u00a0' || r == '\t' }
	needed := false
	for _, in := range inputs {
		if s.emoji != nil && in.Face == s.emoji {
			for _, r := range in.Text[in.RunStart:in.RunEnd] {
				needed = needed || isSpace(r)
			}
		}
	}
	if !needed {
		return inputs
	}
	textFace := s.ResolveFace(' ')
	var out []shaping.Input
	for _, in := range inputs {
		if in.Face != s.emoji {
			out = append(out, in)
			continue
		}
		for start := in.RunStart; start < in.RunEnd; {
			space, end := isSpace(in.Text[start]), start+1
			for end < in.RunEnd && isSpace(in.Text[end]) == space {
				end++
			}
			part := in
			part.RunStart, part.RunEnd = start, end
			if space {
				part.Face = textFace
			}
			out = append(out, part)
			start = end
		}
	}
	return out
}
