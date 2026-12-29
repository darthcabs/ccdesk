package main

import (
	_ "embed"
	"log"

	"gioui.org/font"
	"gioui.org/font/opentype"
)

// Noto Color Emoji, under the SIL Open Font License (NotoColorEmoji-LICENSE.txt).
//
//go:embed assets/NotoColorEmoji.ttf
var notoEmoji []byte

func emojiFont() font.FontFace {
	face, err := opentype.Parse(notoEmoji)
	if err != nil {
		log.Println("emoji font:", err)
		return font.FontFace{}
	}
	return font.FontFace{Font: font.Font{Typeface: "Noto Color Emoji"}, Face: face}
}
