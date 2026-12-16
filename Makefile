# ccdesk — native Claude Code desktop client
GO      ?= go
PREFIX  ?= $(HOME)/.local
BIN     := ccdesk
SOURCES := $(wildcard *.go) go.mod go.sum $(shell find third_party -name '*.go' -o -name '*.c' -o -name '*.h')

$(BIN): $(SOURCES)
	$(GO) build -trimpath -ldflags="-s -w -X 'gioui.org/app.ID=ccdesk'" -o $(BIN) .

## install: build and install ccdesk, its launcher entry and icon under PREFIX
install: $(BIN)
	install -Dm755 $(BIN) $(PREFIX)/bin/ccdesk
	install -Dm644 ccdesk.desktop $(PREFIX)/share/applications/ccdesk.desktop
	install -Dm644 assets/ccdesk.svg $(PREFIX)/share/icons/hicolor/scalable/apps/ccdesk.svg
	-update-desktop-database $(PREFIX)/share/applications 2>/dev/null
	-gtk-update-icon-cache -q $(PREFIX)/share/icons/hicolor 2>/dev/null

## windows: cross-compile ccdesk.exe (with icon, manifest and version info) into dist/windows
WINDRES ?= x86_64-w64-mingw32-windres
VERSION := $(shell git describe --tags --always 2>/dev/null || echo v0.0.0)
# "v0.2.0-9-gabc1234" -> 0,2,0,9 for the numeric FILEVERSION
VERNUMS := $(shell echo $(VERSION) | sed -E 's/^v//; s/-g[0-9a-f]+$$//; s/-dirty$$//' | tr '.-' '  ')
ICON_SIZES := 16 20 24 32 40 48 64 96 128 256

build/ccdesk.ico: assets/ccdesk.svg
	@mkdir -p build/icon
	for s in $(ICON_SIZES); do rsvg-convert -w $$s -h $$s assets/ccdesk.svg -o build/icon/$$s.png; done
	magick $(foreach s,$(ICON_SIZES),build/icon/$(s).png) $@

rsrc_windows_amd64.syso: winres/ccdesk.rc winres/ccdesk.manifest build/ccdesk.ico FORCE
	set -- $(VERNUMS) 0 0 0 0; $(WINDRES) -O coff \
		-DVER_MAJ=$$1 -DVER_MIN=$$2 -DVER_PAT=$$3 -DVER_BUILD=$$4 '-DVER_STR=\"$(VERSION)\"' \
		-i winres/ccdesk.rc -o $@

windows: rsrc_windows_amd64.syso
	@mkdir -p dist/windows
	GOOS=windows GOARCH=amd64 $(GO) build -trimpath -ldflags="-s -w -H=windowsgui -X 'gioui.org/app.ID=ccdesk'" -o dist/windows/ccdesk.exe .

## connector: download and verify the claude-agent-acp connector
connector:
	./scripts/install-connector.sh

## uninstall: remove what `make install` installed (not your config or Claude data)
uninstall:
	rm -f $(PREFIX)/bin/ccdesk $(PREFIX)/share/applications/ccdesk.desktop \
	      $(PREFIX)/share/icons/hicolor/scalable/apps/ccdesk.svg

## test: run the unit tests
test:
	$(GO) test ./...

## run: build and start ccdesk from the source tree
run: $(BIN)
	./$(BIN)

clean:
	rm -rf $(BIN) build dist rsrc_windows_amd64.syso

help:
	@grep -E '^## ' Makefile | sed 's/^## /  make /'

.PHONY: install windows connector uninstall test run clean help FORCE
FORCE:
