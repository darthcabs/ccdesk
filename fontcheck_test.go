package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func TestLoadFamilies(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for name, b := range map[string][]byte{"mono.ttf": gomono.TTF, "sans.ttf": goregular.TTF, "broken.ttf": []byte("no font")} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, p)
	}
	files = append(files, filepath.Join(dir, "gone.ttf"))
	faces, missing := loadFamilies(files, []string{"go mono", "Nope"})
	if len(faces) != 1 || faces[0].Font.Typeface != "Go Mono" {
		t.Errorf("faces: %+v", faces)
	}
	if !slices.Equal(missing, []string{"Nope"}) {
		t.Errorf("missing: %q", missing)
	}
}
