package main

import "testing"

func TestPickThemeDropsCustomBackground(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	cfg := Config{Accounts: []AccountConfig{{Name: "A", Theme: "dark", Accent: "#29f7ff", Background: "#061321"}, {Name: "B", Theme: "dark"}}}
	a := &Account{Cfg: &cfg.Accounts[0]}
	u := &UI{app: &App{cfg: cfg}}
	if got := themeLabel(*a.Cfg); got != "Dark · custom background" {
		t.Errorf("label %q", got)
	}
	u.pickTheme(a, "dark")
	if a.Cfg.Background != "" || a.Cfg.Accent != "#29f7ff" || a.Pal.Bg != paletteFor(cfg.Accounts[1]).Bg {
		t.Errorf("after picking: %+v, bg %v", *a.Cfg, a.Pal.Bg)
	}
}
