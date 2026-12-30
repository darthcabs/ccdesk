<div align="center">

<img src="assets/ccdesk.svg" width="112" alt="ccdesk icon">

# ccdesk

**A fast, native desktop app for Claude Code on Linux and Windows.**

No Electron, no browser engine: a single ~9 MB Go binary that talks to Claude Code
and gives it a proper window, with every conversation one click away, your work and personal
accounts side by side, and Claude's thinking streaming in as it happens.

![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)
![Go 1.24+](https://img.shields.io/badge/go-1.24%2B-00ADD8.svg)
![Platform: Linux · Wayland](https://img.shields.io/badge/platform-Linux%20%C2%B7%20Wayland-555.svg)
![Platform: Windows 10/11](https://img.shields.io/badge/platform-Windows%2010%2F11-555.svg)

</div>

<p align="center">
  <img src="assets/screenshot-windows.png" width="900"
       alt="ccdesk on Windows 11 in dark mode: the session list on the left, and a conversation with a tool call and formatted Markdown on the right, in the Windows accent color">
  <br>
  <sub>ccdesk on Windows 11: dark mode, the system accent color, Mica title bar.</sub>
</p>

---

## Contents

- [Why ccdesk](#why-ccdesk)
- [Features](#features)
- [How it works](#how-it-works)
- [Requirements](#requirements)
- [Installation](#installation)
- [Getting started](#getting-started)
- [Keyboard and mouse](#keyboard-and-mouse)
- [Accounts](#accounts)
- [Appearance](#appearance)
- [Configuration reference](#configuration-reference)
- [Troubleshooting](#troubleshooting)
- [Under the hood](#under-the-hood)
- [Development](#development)
- [Limitations](#limitations)
- [License](#license)

---

## Why ccdesk

Claude Code's terminal interface is excellent, but sometimes you want a window: proportional
fonts, a sidebar of past conversations, images you can paste and copy, text you can select and
quote. The existing GUI options are either editor plugins or Electron apps.

ccdesk is a small native client instead. It's written in Go with [Gio](https://gioui.org), draws
everything on the GPU, and starts instantly. Claude Code itself does all the agent work through
its official connector, so you keep your settings, `CLAUDE.md` files, skills, MCP servers,
permissions and history, exactly as they are in the terminal.

## Features

### Conversations
- **Every session, one list.** All your Claude Code sessions from every project folder,
  including ones started in the terminal, newest first, searchable by title or folder.
  Click to resume.
- **Side by side.** Up to four conversations next to each other, with any mix of accounts, each with
  its own message box: give Claude and Codex the same question and compare the answers. Split with
  the button in the header or Ctrl+\, or right-click a session → **Open beside**. The colored line under
  a header marks the pane that the sidebar and the shortcuts act on.
- **Right-click a session** to rename it, remove it from the list, or **open it in the Claude
  Code CLI**: a terminal opens in the session's folder running `claude --resume <id>` for that
  account. (The CLI's own `/resume` list leaves out sessions started through the Agent SDK,
  which includes ccdesk's, so this is the way back into them from a terminal.)
- **Live thinking.** Claude's reasoning streams in as it thinks, then stays readable above the
  answer ("▾ Thought for 12s"). Click the header to fold it.
- **Compaction in one line.** When Claude summarizes a long conversation to free up context, you get
  a small "Conversation compacted" line; click it to read the summary.
- **A real status line.** What Claude is doing right now (*Thinking*, *Running: pytest -q*,
  *Writing*, *Waiting for your permission*), elapsed time and context size, updated every second.
- **Rendered Markdown.** Headings, lists, quotes, tables, inline `code` and code blocks.
- **Tool calls that stay out of the way.** One line each, with a status mark; click to see the
  command, its output, or a colored diff of a file edit.
- **Permission prompts as buttons.** Allow / Deny right in the conversation, plus a desktop
  notification when Claude needs you or finishes while the window is in the background.

### Reading and replying
- **Select anything.** Drag across paragraphs, lists and code; double-click a word, triple-click a
  paragraph. Selection starts even from the empty margins beside the text.
- **Rich copy.** Copied text carries formatting, so it pastes into Teams, email or Docs with bold,
  lists and code intact, and as clean text into a terminal.
- **Reply to a passage.** Right-click a selection → **Reply** quotes it into the message box as
  Markdown (`> …`) with the cursor ready below.

### Writing
- **Paste images** with Ctrl+V (screenshots or image files copied in a file manager), or **drag
  and drop** images and files onto the window, including images dragged out of a browser. Other
  files become `@` mentions, which Claude Code reads in with your message. Click any image in a
  conversation to copy it.
- **Prompt suggestions.** After a turn, Claude's predicted next prompt appears greyed out in the
  message box; press → or Tab to take it.
- **Slash-command autocomplete** for every command and skill the session offers.
- **`@` file mentions** with autocomplete: fuzzy search across the project (respecting `.gitignore`), or browse
  any folder with `@~/` and `@/` (on Windows also `@C:\` and `@\`).
- **Session controls** under the message box: permission mode, model and effort. The last line of
  each menu makes the current choice the default for that account's new sessions, such as Auto mode
  instead of asking every time.
- **Find in the conversation** with Ctrl+F: matches in your messages and Claude's replies,
  "3 of 12", Enter to step through them.
- **Plan usage at a glance:** a small ring beside the Send button fills up as you use your
  5-hour and weekly limits, or on Enterprise your monthly spend limit (yellow from 80%, red when
  a limit is reached). Hover it for each limit's percentage, amount and reset time.

### Accounts and looks
- **Several Claude accounts at once**, such as a personal Pro plan and a company Enterprise seat,
  each with its own login, history and look. With a single account, all of the account UI
  disappears.
- **Themes:** follows your system, live: the current theme on [Omarchy](https://omarchy.org),
  elsewhere the light/dark setting (and on Windows its accent color). Or fixed Light or Dark. Each
  account can have its own accent, background and text color, picked on a color wheel.
- **`/login` and `/logout`** work from inside the app.
- **ChatGPT Codex too:** an account can drive OpenAI's Codex with your ChatGPT plan, in the same
  window (see [ChatGPT Codex accounts](#chatgpt-codex-accounts)).
- **Grok Build too:** an account can drive xAI's `grok` CLI with your SuperGrok or X Premium+ plan
  (see [Grok Build accounts](#grok-build-accounts)).
- **Google Antigravity too:** an account can drive Antigravity's `agy` CLI instead of Claude
  Code, with its sessions, tool calls, permissions, Gemini model and thinking-level menus and
  weekly usage ring in the same window.

### At home on Windows 11
- Dark or light title bar matching the theme, Mica, rounded corners, the system accent color,
  Windows notifications, and `/login` in Windows Terminal.

### Lightweight
- One ~9 MB binary. On the author's machine the app uses about 100 MB of memory, plus about
  80 MB for each account's connector process.

## How it works

```mermaid
flowchart LR
    UI["ccdesk<br/>(Go + Gio window)"]
    subgraph acc1 ["Account: Personal"]
        C1["claude-agent-acp"] --> CC1["Claude Code"]
    end
    subgraph acc2 ["Account: Work"]
        C2["claude-agent-acp"] --> CC2["Claude Code"]
    end
    UI <-->|"ACP · JSON-RPC over stdio"| C1
    UI <-->|"ACP · JSON-RPC over stdio"| C2
    CC1 --- D1[("~/.claude")]
    CC2 --- D2[("~/.claude-work")]
```

ccdesk speaks the [Agent Client Protocol](https://agentclientprotocol.com) (ACP) to
[`claude-agent-acp`](https://github.com/agentclientprotocol/claude-agent-acp), the official
connector that runs Claude Code behind ACP clients such as Zed. ccdesk starts one connector per
account, each pointed at a different Claude config folder through `CLAUDE_CONFIG_DIR`, the same
mechanism as running `CLAUDE_CONFIG_DIR=~/.claude-work claude` in a terminal.

Everything that makes Claude Code what it is (tools, permissions, sessions, `CLAUDE.md`, skills,
MCP, hooks, models) happens in Claude Code. ccdesk is the window.

## Requirements

| | |
|---|---|
| **OS** | Linux with a **Wayland** compositor (developed on Hyprland; GNOME and KDE should work), or **Windows 10/11** x64 (tested on Windows 11). macOS support is planned. |
| **Claude** | A Claude account that works with Claude Code (Pro, Max, Team, Enterprise, or Console) |
| **To build** | Go 1.24 or newer, a C compiler, and the Wayland, X11, EGL and Vulkan development headers that Gio needs (below). The Windows build is cross-compiled from Linux (see [Windows](#windows)). |
| **At runtime (Windows)** | Nothing to install besides the connector. Windows Terminal is used for `/login` when present. |
| **At runtime (Linux)** | `wl-clipboard` for image copy and paste · a terminal reachable through `xdg-terminal-exec` for `/login` · optional: `notify-send` (libnotify) for notifications, `gsettings` for the Auto theme |

Build dependencies by distribution:

```sh
# Arch
sudo pacman -S go gcc pkgconf wayland libxkbcommon-x11 libx11 libxcursor libxfixes \
               mesa vulkan-headers wl-clipboard curl

# Debian / Ubuntu
sudo apt install golang gcc pkg-config libwayland-dev libx11-dev libx11-xcb-dev \
                 libxkbcommon-x11-dev libxcursor-dev libxfixes-dev libegl1-mesa-dev \
                 libgles2-mesa-dev libffi-dev libvulkan-dev wl-clipboard curl

# Fedora
sudo dnf install golang gcc pkgconf wayland-devel libX11-devel libxkbcommon-x11-devel \
                 libXcursor-devel libXfixes-devel mesa-libEGL-devel mesa-libGLES-devel \
                 vulkan-headers wl-clipboard curl
```

## Installation

### Linux

```sh
git clone https://github.com/darthcabs/ccdesk.git
cd ccdesk

make connector   # download claude-agent-acp, verify its SHA-256, install to ~/.local/lib
make install     # build ccdesk, install to ~/.local/bin with a launcher entry and icon
```

Then start **ccdesk** from your app launcher, or run `ccdesk`.

- `make connector` installs a pinned connector release (currently v0.120.1, x86-64 or arm64, the same version as the Windows instructions) to
  `~/.local/lib/claude-agent-acp/<version>` and links `current` to it. Running it again is safe.
- `make install` respects `PREFIX` (default `~/.local`). `make uninstall` removes the binary,
  launcher entry and icon, and never touches your configuration or Claude data.
- `make help` lists the other targets (`run`, `test`, `clean`, `windows`).

### Windows

1. Download `ccdesk-<version>-windows-x64.zip` from the
   [latest release](https://github.com/darthcabs/ccdesk/releases/latest) and extract it to a
   folder of your own, for example `C:\ccdesk`.
2. Download the official connector,
   [`claude-agent-acp-windows-x64.zip` v0.120.1](https://github.com/agentclientprotocol/claude-agent-acp/releases/download/v0.120.1/claude-agent-acp-windows-x64.zip),
   and check it in PowerShell:

   ```powershell
   (Get-FileHash claude-agent-acp-windows-x64.zip).Hash
   # FEB1396B8A1D9DB2B535350752D8F5529FD6F2DA94F3D5B719B9F4B9E2522F6F
   ```

   Extract it into `agents\claude` in that folder, so `claude-agent-acp.exe` and `claude.exe`
   sit together there. (Beside `ccdesk.exe`, as in older versions, works too.)
3. Start `ccdesk.exe`, and pin it to Start or the taskbar if you like.

**Codex, Grok and Antigravity** can be portable too, with nothing to install: put their programs in the
`agents` folder. Copies already on `PATH` are used first.

```text
C:\ccdesk\
  ccdesk.exe
  agents\
    claude\        claude-agent-acp.exe and claude.exe
    codex\         the codex-package archive from Codex's releases (bin\codex.exe, ...),
                   node.exe from the Node.js zip, and
                   codex-acp\ (the codex-acp npm package, with dist\index.js)
    antigravity\   antigravity.exe from Antigravity CLI's releases, renamed to agy.exe
    grok\          grok.exe, xAI's Grok CLI
```

ccdesk.exe isn't code-signed, so Windows SmartScreen may warn on first start: choose **More info**
→ **Run anyway**. To use a connector elsewhere, set `connector` in the config to its full path.

**Building it yourself:** `make windows` cross-compiles `dist/windows/ccdesk.exe` on Linux, with
its icon, version information and manifest. Gio needs no C compiler for Windows; the resources
need `x86_64-w64-mingw32-windres` (mingw-w64 binutils), `rsvg-convert` and ImageMagick.

## Getting started

1. **First launch.** ccdesk finds your Claude Code folder (`~/.claude`, on Windows
   `%USERPROFILE%\.claude`) and lists its sessions. If
   you also keep other accounts in folders named `~/.claude-<name>` (for example
   `~/.claude-work`), each becomes an account automatically.
2. **Not signed in yet?** Type `/login`. A terminal opens with Claude Code's sign-in (Windows
   Terminal on Windows), which continues in your browser. When it finishes, ccdesk reconnects on
   its own.
3. **Start a session** with **+ New session**, choose the project folder, and type.
4. **Resume** any earlier conversation from the sidebar, whether it started in ccdesk or in a
   terminal.

## Keyboard and mouse

| Action | Keys |
|---|---|
| Send | Enter |
| New line | Shift+Enter |
| Stop Claude | Esc, or the **Stop** button (shown while Claude works and the box is empty) |
| Add to the running task | type while Claude works, then Enter or **Send** |
| Bring back a previous message | ↑ in an empty message box (↑ ↓ to step through older ones) |
| Paste image | Ctrl+V |
| Take the suggested prompt | → or Tab, while the message box is empty |
| Slash-command list | type `/`, then ↑ ↓ to choose, Tab or Enter to insert, Esc to close |
| Mention a file | type `@` and part of a path or name (fuzzy, within the project; `@~/` or `@/` browse anywhere), then ↑ ↓, Tab or Enter |
| Find in the conversation | Ctrl+F, then Enter / Shift+Enter for the next / previous match, Esc to close |
| Open a second pane | Ctrl+\, or the split button in the header (a new session, on the account beside **New session**) |
| Open a session in a new pane | Ctrl+click it in the sidebar, or right-click → **Open beside** |
| Go to a pane | Ctrl+1 … Ctrl+4, or click in it |
| Close a pane | Ctrl+W, or ✕ in its header (the session stays in the list and keeps working) |
| Resize panes | drag the line between them; double-click it to make them all equal |
| Scroll a page | PgUp / PgDn |
| Jump to start or end | Ctrl+Home / Ctrl+End |
| Copy selection | Ctrl+C |
| Select a whole reply | Ctrl+A, after clicking in it |
| Select word or paragraph | double-click or triple-click |
| Copy or quote-reply | right-click a selection or paragraph |
| Rename, remove, or open a session in the Claude Code CLI | right-click it in the sidebar |
| Copy an image | click it |
| Resize the sidebar | drag its right edge; double-click the edge for the default width |

Commands handled by ccdesk itself:

| Command | What it does |
|---|---|
| `/login` | Signs the current session's account in, in a terminal. `/login console` uses an Anthropic Console (API) account. |
| `/logout` | Signs the current session's account out. |

Everything else that starts with `/` goes to Claude Code, the same as in the terminal.

## Accounts

Open **⚙ Accounts** at the bottom of the sidebar.

Each account is a Claude Code config folder with its own login, settings and history. For every
account you can set:

- **Name**: identifies the account in ccdesk.
- **Type**: Personal or Enterprise, shown beside the agent's name (Claude, Codex, Grok, Antigravity)
  in the account list, the session list and the header. If two accounts have the same agent
  and type, their names are shown instead.
- **Claude folder**: Claude's default folder (`~/.claude`), or any other folder.
- **New sessions in**: the project folder new sessions start in.
- **Theme** and accent color. A new account's color can be picked right in the form; the rest is
  under **Colors…** once it's saved.

With several accounts, a color drop beside the New-session button shows which one the next session
will use. Click the drop to pick another; ccdesk remembers the choice. A session keeps its account
for good.

**+ Add account** suggests a folder (`~/.claude-<name>`) and a distinct accent. When you save,
ccdesk creates the folder, connects, and opens the login.

**Remove** only removes the account from ccdesk. The folder and its history stay where they are.

### ChatGPT Codex accounts

When adding an account, choose **ChatGPT Codex**. It needs the
[Codex CLI](https://github.com/openai/codex) (`codex`, 0.166 or newer) and Node.js on `PATH`, and
the [codex-acp](https://github.com/agentclientprotocol/codex-acp) connector, which
`make codex-connector` (or `./install-codex-connector.sh`) downloads, checks and installs to
`~/.local/lib/codex-acp`. A `codex-acp` on `PATH` works too, or set `codex_connector` in the config.

- **Login:** `/login` or **Log in** runs `codex login` in a terminal. The first Codex account uses
  `~/.codex`, so if you're already signed in to the CLI there's nothing to do. More accounts get
  their own folder (`CODEX_HOME`).
- **Remove from list** archives the conversation in Codex; `codex unarchive <id>` brings it back.
- **Open in Codex CLI** runs `codex resume <id>`.
- A message sent while Codex works joins the running turn, as with Claude.

### Grok Build accounts

When adding an account, choose **Grok Build**. It needs xAI's [Grok CLI](https://github.com/xai-org/grok-build)
(`grok`) on `PATH`, or its path in `grok` in the config, and a Grok plan that includes Grok Build.
ccdesk runs `grok agent stdio`, its built-in ACP server.

- **Login:** `/login` or **Log in** runs `grok login` in a terminal. The first Grok account uses
  `~/.grok`, others get a folder of their own (`GROK_HOME`).
- **Mode:** Default asks before edits and commands, Auto lets Grok decide what's safe, Plan changes
  nothing until you approve the plan, and Always approve never asks. Grok forgets the mode when a
  session is closed, so a reopened one starts in the account's default mode.
- **Questions and plans** from Grok appear in the conversation, with buttons to answer them.
- **Usage ring:** the plan's weekly or monthly limit.
- **Remove from list** is kept by ccdesk, in `grok-<account>.json` next to the config. The
  conversation itself stays in Grok; `grok sessions delete <id>` deletes it.
- **Open in Grok CLI** runs `grok --resume <id>`.
- A message sent while Grok works joins the running turn, as with Claude.

### Google Antigravity accounts

When adding an account, choose **Google Antigravity** instead of **Claude Code** to drive the
[Antigravity CLI](https://antigravity.google) (`agy`, which must be installed and on `PATH`, or set
`agy` in the config). ccdesk runs `agy acp`, agy's built-in ACP server, so conversations, tool
calls, permissions, modes and the model and thinking-level menus work as they do for Claude.

- **Login:** `/login` or **Log in** runs `agy login` in a terminal. agy keeps its login in the
  system keyring, so there's no folder to choose and only one Antigravity account.
- **Usage ring:** the weekly limit, read from `agy usage`.
- **Rename and Remove from list** are kept by ccdesk (agy can't store them), in
  `antigravity-<account>.json` next to the config. The conversation itself stays in agy.
- **Open in Antigravity CLI** runs `agy --resume <id>`.
- The header shows your Google plan (such as Google AI Plus). Prompt suggestions are Claude-only.

With more than one account, the window takes on the active session's theme, every session in the
sidebar carries its account's color, and the sidebar can be filtered by account.

## Appearance

The **Colors…** button in the header, or on an account's card, opens the appearance picker:

- **Theme**: by default ccdesk follows the system, live. On [Omarchy](https://omarchy.org) that's the
  current Omarchy theme; elsewhere it's the desktop's light/dark preference
  (`org.gnome.desktop.interface color-scheme`, which GNOME, KDE and most current desktops set; on
  Windows, Settings > Personalization > Colors). *Light* and *Dark* are fixed. On Windows the
  built-in themes also take the Windows accent color, in the shade Windows' own apps use for the
  mode, unless you pick one.
- **Colors**: change the **accent**, **background** and **text** color on top of the theme, with
  presets, a color wheel, or `#rrggbb` and RGB values. *Reset colors* returns the selected one to the theme's own. The sidebar,
  cards and code blocks follow the background, and a light background on a dark theme (or the
  reverse) switches the text colors too, unless you picked one. Picking a theme goes back to its
  own background and text.

Font and sizes are set in the config file. If a font family isn't found, ccdesk uses another font
and writes a warning to its log. Some fonts are only found by their short family name: for
example, Nerd Fonts list "CaskaydiaMono Nerd Font" first in `fc-list`, but ccdesk needs
"CaskaydiaMono NF".

## Configuration reference

The configuration lives in `~/.config/ccdesk/config.toml` (or under `$XDG_CONFIG_HOME`), and on
Windows in `%APPDATA%\ccdesk\config.toml`. ccdesk writes it on first run and keeps it up to date
when you change accounts or themes in the app. On Windows the defaults are Segoe UI and Cascadia
Mono, and `connector = "claude-agent-acp.exe"`, which means the one next to `ccdesk.exe`.

```toml
font               = "Ubuntu"        # interface and message font (falls back if not installed)
mono_font          = "Ubuntu Mono"   # code font
font_size          = 18.0            # conversation text size
prompt_font_size   = 0.0             # message box text size; 0 = font_size - 2
ui_scale           = 0.0             # extra zoom; 0 or 1 = none
scroll_speed       = 1.0             # trackpad scrolling multiplier; 1 = same distance as other apps
sidebar_width      = 0.0             # set by dragging the sidebar's edge; 0 = default (330)
new_session_account = ""             # set by the color drop beside + New session; "" = the first account
connector          = "~/.local/lib/claude-agent-acp/current/claude-agent-acp"
codex_connector    = ""              # codex-acp for codex accounts; "" = the installed one
agy                = ""              # Antigravity CLI for antigravity accounts; "" = agy on PATH
grok               = ""              # Grok CLI for grok accounts; "" = grok on PATH
hidden_options     = ["Fast mode", "Agent"]  # session menus not to show under the message box
prompt_suggestions = true            # show Claude's suggested next prompt
show_thinking      = true            # stream Claude's thinking summaries

[[account]]
  name        = "Personal"
  config_dir  = ""                   # "" = Claude's default folder, ~/.claude
  theme       = "auto"               # auto | current (Omarchy) | light | dark
  accent      = "#3b82f6"            # optional
  background  = "#1a1b26"            # optional; the sidebar, cards and code blocks follow it
  foreground  = "#d4d4d4"            # optional; the text color
  default_dir = "~/Projects"

[[account]]
  name        = "Work"
  type        = "enterprise"         # personal | enterprise; "" = guessed from the name
  config_dir  = "~/.claude-work"
  theme       = "auto"
  accent      = "#e8743b"
  default_dir = "~/work"

[[account]]
  name        = "Antigravity"
  agent       = "antigravity"        # "" or "claude" (the default) | "codex" | "grok" | "antigravity"
  theme       = "auto"
  default_dir = "~/Projects"
  [account.defaults]                 # optional: what new sessions start with (set from the menus)
    mode          = "auto"
    thought_level = "high"
```

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| "connector failed" in the sidebar | The connector isn't installed. Run `make connector`, or point `connector` in the config at it. |
| An account shows "not signed in" | Type `/login` in one of its sessions, or press **Log in** on its card in Accounts. |
| `/login` doesn't open anything | No terminal is reachable through `xdg-terminal-exec`. Install it, or configure it for your terminal. |
| Image paste or copy does nothing | `wl-clipboard` (`wl-paste` and `wl-copy`) is missing. |
| The build fails with "version … does not match go tool version" | A version manager exported a `GOROOT` that doesn't match the `go` on your `PATH`. Run `make GO=/path/to/matching/go`, or unset `GOROOT`. |
| Windows: "connector failed … executable file not found" | `claude-agent-acp.exe` isn't next to `ccdesk.exe`. Extract the connector zip into the same folder (see [Windows](#windows)). |
| Windows: SmartScreen blocks ccdesk.exe | It isn't code-signed: **More info** → **Run anyway**. |
| ccdesk froze or crashed | ccdesk logs to `~/.cache/ccdesk/ccdesk.log` (Windows: `%LOCALAPPDATA%\ccdesk\ccdesk.log`). If the window stops responding for 5 seconds, a watchdog writes where every part of the app was at that moment, and `kill -USR1 $(pidof ccdesk)` writes the same on demand without closing it (on Windows, create an empty file named `dump` next to the log: `type nul > %LOCALAPPDATA%\ccdesk\dump`). Please include it in bug reports. |
| Trackpad scrolling feels too slow or fast | Set `scroll_speed` in the config (e.g. `1.5`). |
| Anything else | Each account's connector writes its log to `~/.cache/ccdesk/<account>.log` (Windows: `%LOCALAPPDATA%\ccdesk\<account>.log`). |

## Under the hood

A few things that took some digging, for anyone curious or maintaining a similar client:

- **Prompt suggestions.** The connector only forwards Claude Code's `prompt_suggestion` messages
  to clients that announce JetBrains' ACP extension (`_meta.jetbrains.air`), and Claude Code
  disables suggestions in SDK mode unless `CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION` is set. ccdesk
  does both, passing the variable through the per-session options. The extension also changes
  how command output arrives (fenced as console code), which ccdesk unwraps.
- **Live thinking.** Without `CLAUDE_CODE_THINKING_DISPLAY=summarized`, no thinking text crosses
  the connector at all, only the fact that Claude is thinking. ccdesk sets it for each connector.
- **Login.** The connector can't run an interactive sign-in itself. With the `terminal-auth`
  client capability it returns the exact command, which ccdesk runs in a terminal pinned to the
  right account, then restarts that connector.
- **Selectable rich text.** Gio has no widget for formatted, selectable text, so ccdesk wraps and
  shapes Markdown spans itself (`richsel.go`) to know where every character is.
- **Patched Gio.** `third_party/gio` is Gio v0.10.3 with additions:
  - Wayland: accepting drag-and-drop from other apps, offering `text/html` alongside plain text
    on the clipboard, and `cursor-shape-v1`, so the compositor draws cursors from your system
    theme (`app/os_wayland.go` plus generated protocol code).
  - Windows: an OLE drop target (files, PNG, bitmaps, images dragged from browsers as virtual
    files, text) and "HTML Format" on the clipboard (`app/ccdesk_windows.go`, hooked into
    `app/os_windows.go`). The hooks both platforms share are declared in `app/ccdesk_hooks.go`.
- **Windows notifications without app registration.** A WinRT toast needs an installed app
  identity, which a plain EXE doesn't have. ccdesk shows a notification-area balloon instead,
  which Windows 10 and 11 present as a regular toast (and which respects Do Not Disturb).
- **No orphaned Claude processes on Windows.** Each connector runs in its own job object, so
  closing it, or ccdesk, also ends the `claude.exe` and MCP servers it started.

## Development

```sh
make run      # build and start from the source tree
make test     # unit tests: selection, rich copy, account detection, themes, @ completion, limits
make windows  # cross-compile dist/windows/ccdesk.exe
```

| File | Responsibility |
|---|---|
| `acp.go` | JSON-RPC client for the connector |
| `agents.go` | what differs for Antigravity accounts (`agy acp`, usage, login, rename/remove) |
| `acctpick.go` | the + New session button and its color drop |
| `codex.go` | what differs for Codex accounts (connector, quota labels, steering) |
| `grok.go` | what differs for Grok accounts (modes, usage, questions, plan approval) |
| `agentdirs.go` | the `agents` folder beside ccdesk.exe (Windows) |
| `newcfg.go` | the settings a new session starts with |
| `toolinput.go` | tool calls' arguments as readable text, for tool and permission cards |
| `compact.go` | the "Conversation compacted" line |
| `filter.go`, `sideresize.go` | the session list's account filter, dragging the sidebar's edge |
| `quota.go`, `find.go`, `cli.go` | usage ring, Ctrl+F, Open in the agent's CLI |
| `model.go` | accounts, sessions, conversation state and ACP updates |
| `ui.go` | window layout: sidebar, conversation, message box, menus |
| `richsel.go`, `markdown.go`, `table.go`, `richhtml.go` | Markdown parsing, selectable rich text, tables, HTML copy |
| `accounts.go`, `auth.go` | Accounts screen, `/login` and `/logout` |
| `palette.go`, `omtheme.go` | built-in themes, custom colors, Omarchy's current theme |
| `colorpick.go` | the color wheel, slider and fields |
| `ctxmenu.go`, `clip_*.go` | right-click menu, image clipboard |
| `limits.go` | readable usage-limit messages |
| `*_unix.go`, `*_windows.go` | platform code: paths, logging, login terminal, clipboard, window, notifications |
| `winres/` | Windows icon, version information and manifest (`make windows`) |
| `third_party/gio` | patched Gio (see above) |

Debugging switches, as environment variables: `CCDESK_DEBUG=1` (verbose log),
`CCDESK_OPEN=<title>` (open a session at startup), `CCDESK_NEW=<account>`,
`CCDESK_ACCOUNTS=1`, `CCDESK_PICKER=<account>`, `CCDESK_TESTMENU=open|reply`,
`CCDESK_PROMPT=<text>` (with `CCDESK_NEW`, sends one prompt once connected), `CCDESK_TESTCOPY=1`, `CCDESK_TESTQUOTA=1` (shows the usage details without hovering the ring), `CCDESK_TESTFIND=<text>` (starts with the find bar open on that text), `CCDESK_TESTLONG=<lines>` (adds a fake pasted log of that many lines to the opened session, to check that huge messages stay fast), `CCDESK_TESTFREEZE=1` (holds the UI for 7 s to exercise the watchdog), `CCDESK_TESTTICK=1` (redraws every 300 ms, as while Claude works), `CCDESK_DEBUG_LOGIN=1` (`/login` runs `claude auth status` instead).

## Limitations

- **Linux needs Wayland.** Image clipboard, drag and drop, rich copy and themed cursors rely on
  it, and X11 is untested.
- **Windows:** x64 only, tested on Windows 11; Windows 10 should work but is untested. The
  connector is installed by hand (see [Windows](#windows)). Mica shows in the title bar only,
  since the window's content is drawn opaque.
- **macOS support is planned.**
- **Panes need room:** 360 px each. In a narrower window only the current pane shows, with a button
  such as "1 of 3" to step through them. The layout isn't remembered after closing ccdesk.
- **No editor.** File edits appear as diffs inside tool calls; there's no file tree or diff review
  screen.
- **Claude asking you multiple-choice questions** (the `AskUserQuestion` tool) isn't supported yet.
- **Pinned connector.** `make connector` installs a tested connector version. Newer versions
  usually work, but ccdesk relies on a few of the connector's undocumented details (see
  [Under the hood](#under-the-hood)).

## License

ccdesk is released under the [MIT License](LICENSE).

`third_party/gio` is [Gio](https://gioui.org), dual-licensed under the Unlicense and MIT; see
[its license](third_party/gio/LICENSE).

Emojis are drawn with [Noto Color Emoji](https://github.com/googlefonts/noto-emoji), which is built into
ccdesk and licensed under the [SIL Open Font License 1.1](assets/NotoColorEmoji-LICENSE.txt).

ccdesk is an independent project and isn't affiliated with or endorsed by Anthropic. Claude and
Claude Code are trademarks of Anthropic.
