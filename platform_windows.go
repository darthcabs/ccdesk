package main

// Windows specifics; platform_unix.go has the Linux ones.

import (
	"encoding/binary"
	"image/color"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	defaultFont     = "Segoe UI"
	defaultMonoFont = "Cascadia Mono" // Windows 11; Gio falls back to Consolas & co. on 10
	// The default connectors are looked up in the agents folder, then beside
	// ccdesk.exe (see agentdirs.go). claude.exe goes next to its connector.
	defaultConnector      = "claude-agent-acp.exe"
	defaultCodexConnector = `codex-acp\dist\index.js`
)

// localAppData is %LOCALAPPDATA%, falling back to the home folder's AppData\Local.
func localAppData() string {
	if d := os.Getenv("LOCALAPPDATA"); d != "" {
		return d
	}
	return filepath.Join(home(), "AppData", "Local")
}

// symbolFallback is appended to the configured fonts (Segoe UI lacks ⚙ ↻ ✻ and friends; Gio takes a comma-separated fallback list).
const symbolFallback = ", Segoe UI Symbol, Segoe UI Emoji"

// exeSuffix is the platform's executable file extension.
const exeSuffix = ".exe"

// cacheDir holds ccdesk's logs (%LOCALAPPDATA%\ccdesk).
func cacheDir() string { return filepath.Join(localAppData(), "ccdesk") }

// configDir holds config.toml (%APPDATA%\ccdesk).
func configDir() string {
	d, err := os.UserConfigDir() // %APPDATA%
	if err != nil {
		d = filepath.Join(home(), "AppData", "Roaming")
	}
	return filepath.Join(d, "ccdesk")
}

// connectorPath resolves the configured connector: a bare name or relative
// path is looked up in the agents folder, then in ccdesk.exe's own folder.
func connectorPath(p string) string {
	p = expandHome(p)
	if filepath.IsAbs(p) {
		return p
	}
	if exe, err := os.Executable(); err == nil {
		return bundledPath(filepath.Dir(exe), p)
	}
	return p
}

// useBundledAgents puts the programs in the agents folder beside ccdesk.exe on
// PATH, for ccdesk and the agents it starts.
func useBundledAgents() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	old := os.Getenv("PATH")
	if p := withBundledAgents(old, filepath.Dir(exe)); p != old {
		os.Setenv("PATH", p)
	}
}

const fontsKey = `Software\Microsoft\Windows NT\CurrentVersion\Fonts`

// registeredFonts lists the font files apps have registered from their own
// folders, in a subkey per app. Windows Terminal brings Cascadia Mono that way,
// so on Windows 11 it isn't in any font folder.
func registeredFonts() []string {
	return append(fontFiles(registry.CURRENT_USER, fontsKey), fontFiles(registry.LOCAL_MACHINE, fontsKey)...)
}

// fontFiles returns the full paths among a Fonts key's values and its subkeys'.
// Bare file names are in the Windows font folder, which Gio scans itself.
func fontFiles(root registry.Key, path string) (files []string) {
	k, err := registry.OpenKey(root, path, registry.READ)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadValueNames(-1)
	for _, n := range names {
		if v, _, err := k.GetStringValue(n); err == nil && filepath.IsAbs(v) {
			files = append(files, v)
		}
	}
	subs, _ := k.ReadSubKeyNames(-1)
	for _, s := range subs {
		files = append(files, fontFiles(root, path+`\`+s)...)
	}
	return files
}

// noConsole keeps a console program started by ccdesk (a GUI app, so it has no
// console to share) from flashing up a console window of its own.
func noConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}

// adoptChild puts a started child in its own job object and returns a function
// that ends the whole process tree. Process.Kill only ends the connector itself,
// leaving claude.exe (and MCP servers) running; the job also takes them down
// when ccdesk exits or crashes, since its handle closes then.
func adoptChild(cmd *exec.Cmd) (killTree func()) {
	if cmd.Process == nil {
		return nil
	}
	j, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(j, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(j)
		return nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		windows.CloseHandle(j)
		return nil
	}
	defer windows.CloseHandle(h)
	if err := windows.AssignProcessToJobObject(j, h); err != nil {
		windows.CloseHandle(j)
		return nil
	}
	var once sync.Once
	return func() { once.Do(func() { windows.CloseHandle(j) }) }
}

const personalizeKey = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`

// queryDark reads Settings > Personalization > Colors > "Choose your app mode".
func queryDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalizeKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && v == 0
}

// systemAccent is the Windows accent color, in the shade Windows' own apps use
// for it in the given mode (lighter on dark backgrounds, darker on light ones).
func systemAccent(dark bool) (color.NRGBA, bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\Accent`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		// AccentPalette: 8 RGBA colors, light3 light2 light1 accent dark1 dark2 dark3 (+1).
		if b, _, err := k.GetBinaryValue("AccentPalette"); err == nil && len(b) >= 32 {
			i := 4 * 4 // dark1 on light backgrounds
			if dark {
				i = 1 * 4 // light2 on dark backgrounds
			}
			return color.NRGBA{b[i], b[i+1], b[i+2], 0xff}, true
		}
	}
	d, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\DWM`, registry.QUERY_VALUE)
	if err != nil {
		return color.NRGBA{}, false
	}
	defer d.Close()
	v, _, err := d.GetIntegerValue("AccentColor") // 0xAABBGGRR
	if err != nil {
		return color.NRGBA{}, false
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v))
	return color.NRGBA{b[0], b[1], b[2], 0xff}, true
}

// fileURLPath turns a file:// URL into a local path: file:///C:/x → C:\x,
// file://server/share/x → \\server\share\x.
func fileURLPath(u *url.URL) string {
	p := u.Path
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return `\\` + u.Host + filepath.FromSlash(p)
	}
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

// pathSeps are the characters that separate folders in a typed path.
const pathSeps = `/\`

// isBrowsePath reports whether an @-query is a path outside the project to
// complete from the filesystem: C:\..., \..., /..., ~\... or ~/....
func isBrowsePath(q string) bool {
	if strings.HasPrefix(q, "~/") || strings.HasPrefix(q, `~\`) || strings.ContainsAny(q[:min(len(q), 1)], pathSeps) {
		return true
	}
	return len(q) >= 3 && q[1] == ':' && strings.ContainsRune(pathSeps, rune(q[2])) &&
		((q[0] >= 'a' && q[0] <= 'z') || (q[0] >= 'A' && q[0] <= 'Z'))
}
