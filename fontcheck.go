package main

import (
	"io"
	"log"
	"os"
	"strings"

	"gioui.org/font"
	"gioui.org/font/opentype"
	"gioui.org/layout"
	"gioui.org/widget"
	"github.com/go-text/typesetting/fontscan"
)

// findFonts looks for the configured font families. Gio only scans the font
// folders, so for a family that isn't there it loads the files other apps have
// registered with the system (extra, for Gio's shaper). It logs and returns the
// families still missing, so the UI can show a warning too.
// Gio silently falls back to another font when a family is missing, so a
// mistyped name would otherwise go unnoticed. A common trap: fontconfig
// (fc-list) shows the typographic name first ("CaskaydiaMono Nerd Font"),
// but Gio's scanner matches the legacy family name ("CaskaydiaMono NF").
//
// It runs before the shaper is created and uses the same index cache, so
// Gio reuses the fresh index instead of rescanning. families may hold
// comma-separated lists, like a font.Typeface.
func findFonts(families ...string) (extra []font.FontFace, missing []string) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return nil, nil // Gio would skip system fonts too; nothing useful to check
	}
	fm := fontscan.NewFontMap(log.New(io.Discard, "", 0))
	if err := fm.UseSystemFonts(cacheDir); err != nil {
		log.Printf("font check: could not load system fonts: %v", err)
		return nil, nil
	}
	for _, list := range families {
		for _, fam := range strings.Split(list, ",") {
			fam = strings.TrimSpace(fam)
			if fam == "" {
				continue
			}
			if _, ok := fm.FindSystemFont(fam); !ok {
				missing = append(missing, fam)
			}
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}
	extra, missing = loadFamilies(registeredFonts(), missing)
	for _, fam := range missing {
		log.Printf("font check: font family %q not found; another font will be used instead. "+
			"Check the name in %s (some fonts need their short family name, e.g. \"CaskaydiaMono NF\")",
			fam, configPath())
	}
	return extra, missing
}

// loadFamilies loads the faces of the wanted families from font files, and
// returns the families none of the files has.
func loadFamilies(files, families []string) (faces []font.FontFace, missing []string) {
	found := map[string]bool{}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		ffs, err := opentype.ParseCollection(b)
		if err != nil {
			continue
		}
		for _, ff := range ffs {
			for _, fam := range families {
				if strings.EqualFold(string(ff.Font.Typeface), fam) {
					faces = append(faces, ff)
					found[fam] = true
					break
				}
			}
		}
	}
	for _, fam := range families {
		if !found[fam] {
			missing = append(missing, fam)
		}
	}
	return faces, missing
}

// withFontWarning draws w (the conversation panel), then floats a card across
// the panel's top naming the fonts that weren't found, until it's closed.
func (u *UI) withFontWarning(w layout.Widget) layout.Widget {
	return func(gtx C) D {
		d := w(gtx)
		u.layoutFontWarning(gtx)
		return d
	}
}

func (u *UI) layoutFontWarning(gtx C) {
	if len(u.fontWarn) == 0 {
		return
	}
	if u.fontWarnClose.Clicked(gtx) {
		u.fontWarn = nil
		return
	}
	names := make([]string, len(u.fontWarn))
	for i, f := range u.fontWarn {
		names[i] = "\u201c" + f + "\u201d"
	}
	title := "Font not found: " + strings.Join(names, ", ")
	body := "ccdesk is using another font instead. Check the name in " + shortenHome(configPath()) +
		". Some fonts need their short family name, like \u201cCaskaydiaMono NF\u201d instead of \u201cCaskaydiaMono Nerd Font\u201d."

	gtx.Constraints.Min.Y = 0
	layout.UniformInset(16).Layout(gtx, func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X // full panel width, minus the padding
		return bgBox(gtx, u.p.Side, 8, func(gtx C) D {
			return widget.Border{Color: u.p.Red, CornerRadius: 8, Width: 1}.Layout(gtx, func(gtx C) D {
				return layout.Inset{Top: 10, Bottom: 12, Left: 14, Right: 6}.Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Start}.Layout(gtx,
						layout.Flexed(1, func(gtx C) D {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(u.label(title, u.size*0.85, u.p.Red, true).Layout),
								layout.Rigid(layout.Spacer{Height: 4}.Layout),
								layout.Rigid(u.label(body, u.size*0.8, u.p.Fg, false).Layout),
							)
						}),
						layout.Rigid(func(gtx C) D { return u.findButton(gtx, &u.fontWarnClose, "\u2715") }),
					)
				})
			})
		})
	})
}
