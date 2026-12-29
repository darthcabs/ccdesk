package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/op"
)

func readCloser(s string) io.ReadCloser { return io.NopCloser(strings.NewReader(s)) }

func main() {
	setupLogging()
	go dumpOnSignal()
	log.Printf("ccdesk starting (pid %d)", os.Getpid())
	useBundledAgents()
	cfg := loadConfig()
	a := &App{cfg: cfg, sessions: map[string]*Session{}}
	for i := range a.cfg.Accounts {
		ac := &a.cfg.Accounts[i]
		a.accounts = append(a.accounts, &Account{Idx: i, Cfg: ac, Pal: paletteFor(*ac)})
	}
	if len(a.accounts) == 0 {
		log.Fatal("no accounts configured in ", configPath())
	}

	scale := cfg.UIScale
	if scale <= 0 {
		scale = 1
	}

	go func() {
		w := new(app.Window)
		ww, wh := initialWindowSize()
		w.Option(app.Title("ccdesk"), app.Size(ww, wh))
		a.invalidate = w.Invalidate
		for _, acct := range a.accounts {
			go a.startAccount(acct)
		}
		go watchTheme(a)
		go watchLogins(a)
		go watchdog(a, 5*time.Second)
		if os.Getenv("CCDESK_TESTTICK") != "" { // test: redraw constantly, as while Claude works
			go func() {
				for range time.Tick(300 * time.Millisecond) {
					a.invalidate()
				}
			}()
		}
		if os.Getenv("CCDESK_TESTFREEZE") != "" { // test: freeze the UI for 7 s
			go func() {
				time.Sleep(3 * time.Second)
				a.mu.Lock()
				time.Sleep(7 * time.Second)
				a.mu.Unlock()
			}()
		}
		app.TouchpadScrollScale = cfg.ScrollSpeed
		if n := os.Getenv("CCDESK_NEW"); n != "" { // debug: start on a new-session draft
			for _, acct := range a.accounts {
				if acct.Cfg.Name == n {
					a.draftAcct = acct
				}
			}
		}
		if err := run(w, a, scale); err != nil {
			log.Println(err)
		}
		a.mu.Lock()
		var clients []*ACPClient
		for _, acct := range a.accounts {
			if acct.client != nil {
				clients = append(clients, acct.client)
			}
		}
		a.mu.Unlock()
		for _, c := range clients {
			c.Close()
		}
		platformExit()
		os.Exit(0)
	}()
	app.Main()
}

// watchTheme reloads palettes that follow the system: Omarchy's current theme
// ("current") or the desktop light/dark setting ("auto").
func watchTheme(a *App) {
	p := filepath.Join(home(), ".local/state/omarchy/current/theme.name")
	var last time.Time
	if st, err := os.Stat(p); err == nil {
		last = st.ModTime()
	}
	lastDark := systemDark()
	lastAccent, _ := systemAccent(lastDark)
	for range time.Tick(2 * time.Second) {
		omarchyChanged := false
		if st, err := os.Stat(p); err == nil && st.ModTime().After(last) {
			last = st.ModTime()
			omarchyChanged = true
			time.Sleep(500 * time.Millisecond) // let the theme switch finish writing files
		}
		a.mu.Lock()
		usesAuto := false
		for _, acct := range a.accounts {
			usesAuto = usesAuto || acct.Cfg.Theme == "auto"
		}
		a.mu.Unlock()
		darkChanged := false
		dark := lastDark
		if usesAuto {
			dark = systemDark()
			if dark != lastDark {
				lastDark, darkChanged = dark, true
			}
		}
		// The Windows accent color tints every built-in theme without its own accent.
		accentChanged := false
		if acc, ok := systemAccent(dark); ok && acc != lastAccent {
			lastAccent, accentChanged = acc, true
		}
		if !omarchyChanged && !darkChanged && !accentChanged {
			continue
		}
		a.mu.Lock()
		for _, acct := range a.accounts {
			t := acct.Cfg.Theme
			if (omarchyChanged && (t == "current" || t == "")) || (darkChanged && t == "auto") ||
				(accentChanged && isBuiltinTheme(t) && acct.Cfg.Accent == "") {
				acct.Pal = paletteFor(*acct.Cfg)
			}
		}
		a.mu.Unlock()
		a.invalidate()
	}
}

func run(w *app.Window, a *App, scale float32) error {
	u := newUI(a)
	u.testSideOpen = os.Getenv("CCDESK_SIDEOPEN") != "" // debug: open the list once the window is narrow
	if v := os.Getenv("CCDESK_PICKER"); v != "" {       // debug: start on an account's theme picker
		for _, acct := range a.accounts {
			if acct.Cfg.Name == v {
				u.openPicker(acct)
			}
		}
	}
	if v := os.Getenv("CCDESK_TESTLONG"); v != "" { // debug: add a message of v lines (a pasted log) to the opened session
		go func() {
			n, _ := strconv.Atoi(v)
			for range 100 {
				time.Sleep(200 * time.Millisecond)
				a.mu.Lock()
				if s := a.active; s != nil && !s.Loading {
					var b strings.Builder
					for i := range n {
						fmt.Fprintf(&b, "Notice: /Stage[main]/Profile::Base/File[/etc/app/conf.d/%05d.conf]/content: content changed '{sha256}9f86d081' to '{sha256}60303ae2'\n", i)
					}
					s.add(&Item{Kind: KUser, Text: b.String()})
					a.mu.Unlock()
					a.invalidate()
					return
				}
				a.mu.Unlock()
			}
		}()
	}
	if q := os.Getenv("CCDESK_TESTFIND"); q != "" { // debug: start with the find bar open on q
		u.find.open = true
		u.find.editor.SingleLine = true
		u.find.editor.SetText(q)
	}
	if v := os.Getenv("CCDESK_ACCOUNTS"); v != "" { // debug: start on the Accounts screen
		u.openAccounts()
		if v == "add" || v == "addsave" {
			u.addAccountDraft()
		}
		if v == "addsave" {
			go func() {
				time.Sleep(4 * time.Second)
				a.mu.Lock()
				u.saveAccounts()
				a.mu.Unlock()
				a.invalidate()
			}()
		}
	}
	app.ExternalDragHook = func(active bool) {
		a.mu.Lock()
		u.dragOver = active
		a.mu.Unlock()
		a.invalidate()
	}
	app.ExternalDropHook = func(mime string, data []byte) {
		if mime, data = normalizeDrop(mime, data); len(data) == 0 {
			return
		}
		a.mu.Lock()
		u.handleDrop(mime, data)
		a.mu.Unlock()
		a.invalidate()
	}
	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.ConfigEvent:
			a.mu.Lock()
			a.focused = e.Config.Focused
			a.mu.Unlock()
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			if os.Getenv("CCDESK_DEBUG") != "" {
				log.Printf("metric px/dp=%.3f size=%v", gtx.Metric.PxPerDp, e.Size)
			}
			gtx.Metric.PxPerDp *= scale
			gtx.Metric.PxPerSp *= scale
			a.mu.Lock()
			u.Layout(gtx)
			pal := u.p
			a.mu.Unlock()
			e.Frame(gtx.Ops)
			platformFrame(pal)
		default:
			platformEvent(e)
		}
	}
}
