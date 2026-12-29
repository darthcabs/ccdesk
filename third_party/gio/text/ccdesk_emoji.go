// SPDX-License-Identifier: Unlicense OR MIT

package text

// ccdesk: color emoji, all from the one font given with WithEmojiFont. It isn't
// one of the font map's, as it would also draw symbols such as ⚙ as pictures and
// take spaces from it, which are as wide as an emoji there.

import (
	"slices"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
)

// emojiTable has the characters shown as emoji by default (Unicode's
// Emoji_Presentation), and all of the pictograph blocks.
var emojiTable = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x20e3, 0x20e3, 1}, // keycap, see joinEmojis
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

// WithEmojiFont sets the font that emojis are drawn with.
func WithEmojiFont(f FontFace) ShaperOption {
	return func(s *Shaper) { s.config.emoji = f }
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
		if hasGlyph(s.emoji, r) {
			return s.emoji
		}
	}
	face := s.fontMap.ResolveFace(r)
	if !hasGlyph(face, r) {
		if hasGlyph(s.emoji, r) {
			return s.emoji
		}
	}
	return face
}

// joinEmojis puts each emoji made of several characters in a single run of the
// emoji font. The segmenter picks a font for one character at a time, so it
// breaks emojis at the characters that are plain text by themselves: the sign
// in 🤷‍♂️, the heart in ❤️‍🔥, the digit in 1️⃣.
func (s *shaperImpl) joinEmojis(inputs []shaping.Input) []shaping.Input {
	if len(inputs) == 0 {
		return inputs
	}
	text, end := inputs[0].Text, inputs[len(inputs)-1].RunEnd
	var out []shaping.Input
	next := 0 // the input holding the position, whose RunStart moves along
	for i := inputs[0].RunStart; i < end; {
		stop, emoji := emojiSequence(text[:end], i)
		if !emoji || !hasGlyph(s.emoji, text[i]) {
			i = stop
			continue
		}
		for next < len(inputs) && inputs[next].RunEnd <= i {
			out = append(out, inputs[next])
			next++
		}
		joined := inputs[next]
		if joined.Face == s.emoji && joined.RunEnd >= stop {
			i = stop // already whole
			continue
		}
		if joined.RunStart < i {
			before := joined
			before.RunEnd = i
			out = append(out, before)
		}
		joined.RunStart, joined.RunEnd, joined.Face = i, stop, s.emoji
		out = append(out, joined)
		for next < len(inputs) && inputs[next].RunEnd <= stop {
			next++
		}
		if next < len(inputs) {
			inputs[next].RunStart = max(inputs[next].RunStart, stop)
		}
		i = stop
	}
	return append(out, inputs[next:]...)
}

// emojiSequence is the end of the character or emoji that starts at i, and
// whether it's an emoji that has to be looked at as a whole.
// https://www.unicode.org/reports/tr51/#EBNF_and_Regex
func emojiSequence(text []rune, i int) (end int, emoji bool) {
	const (
		joiner     = '\u200d'
		asEmoji    = '\ufe0f'
		keycap     = '\u20e3'
		skinFirst  = '\U0001f3fb'
		skinLast   = '\U0001f3ff'
		tagFirst   = '\U000e0020'
		tagLast    = '\U000e007f'
		textDigits = "0123456789#*"
	)
	at := func(i int) rune {
		if i < len(text) {
			return text[i]
		}
		return 0
	}
	single := true
	for {
		base := at(i)
		i++
		styled := at(i) == asEmoji
		if styled {
			i++
		}
		if strings.ContainsRune(textDigits, base) {
			if at(i) == keycap {
				return i + 1, true
			}
			return i, false
		}
		if r := at(i); r >= skinFirst && r <= skinLast {
			styled = true
			i++
		}
		for r := at(i); r >= tagFirst && r <= tagLast; r = at(i) {
			i++
		}
		emoji = emoji || styled || unicode.Is(emojiTable, base)
		if at(i) != joiner || i+1 >= len(text) {
			// by itself, an emoji already has its font
			return i, emoji && (styled || !single)
		}
		single = false
		i++
	}
}

// splitEmojiSpaces gives the spaces in and right after emoji runs the text's own
// font. The segmenter leaves a space in the font of what's before it, which is
// the emoji font or, after an emoji that joinEmojis moved there, a symbol font.
func (s *shaperImpl) splitEmojiSpaces(inputs []shaping.Input) []shaping.Input {
	isSpace := func(r rune) bool { return r == ' ' || r == '\u00a0' || r == '\t' }
	isEmoji := func(in shaping.Input) bool { return s.emoji != nil && in.Face == s.emoji }
	if !slices.ContainsFunc(inputs, isEmoji) {
		return inputs
	}
	textFace := s.ResolveFace(' ')
	var out []shaping.Input
	for i, in := range inputs {
		emoji := isEmoji(in)
		if !emoji && (i == 0 || !isEmoji(inputs[i-1])) {
			out = append(out, in)
			continue
		}
		for start := in.RunStart; start < in.RunEnd; {
			space, end := isSpace(in.Text[start]), start+1
			for end < in.RunEnd && (isSpace(in.Text[end]) == space || !emoji && !space) {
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

// emojiLineBounds makes a line of only emojis as tall as one of text, so that
// the height doesn't change when text is added.
func (s *shaperImpl) emojiLineBounds(in shaping.Input, b shaping.Bounds) shaping.Bounds {
	if in.Face = s.ResolveFace(' '); in.Face == nil {
		return b
	}
	in.Text, in.RunStart, in.RunEnd = []rune{' '}, 0, 1
	text := s.shaper.Shape(in).LineBounds
	return shaping.Bounds{
		Ascent:  max(b.Ascent, text.Ascent),
		Descent: min(b.Descent, text.Descent), // negative, below the baseline
		Gap:     max(b.Gap, text.Gap),
	}
}
