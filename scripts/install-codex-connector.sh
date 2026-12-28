#!/bin/sh
# Install the Codex ACP connector (codex-acp) that ccdesk uses for Codex accounts.
# Downloads a pinned release from npm (one self-contained script; needs Node.js),
# verifies its SHA-256, and installs it to
#   $PREFIX/codex-acp/<version>   with a "current" symlink.
set -eu

VERSION="2.18.0"
SHA256="f48fb195c509ddff3e9f881470bb96398f9decf449a87cb02f92567110aceb13"
PREFIX="${PREFIX:-$HOME/.local/lib}"
URL="https://registry.npmjs.org/@agentclientprotocol/codex-acp/-/codex-acp-$VERSION.tgz"
DEST="$PREFIX/codex-acp/v$VERSION"

if [ -f "$DEST/dist/index.js" ]; then
  echo "codex-acp v$VERSION is already installed in $DEST"
else
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  echo "Downloading codex-acp v$VERSION..."
  curl -fL --progress-bar -o "$tmp/acp.tgz" "$URL"
  echo "$SHA256  $tmp/acp.tgz" | sha256sum -c - >/dev/null || {
    echo "Checksum mismatch: refusing to install." >&2; exit 1; }
  mkdir -p "$DEST"
  tar -xzf "$tmp/acp.tgz" -C "$DEST" --strip-components=1
  echo "Installed to $DEST"
fi
ln -sfn "v$VERSION" "$PREFIX/codex-acp/current"
echo "Linked $PREFIX/codex-acp/current -> v$VERSION"
command -v node >/dev/null || echo "Note: Node.js (node) isn't on PATH; Codex accounts need it." >&2
command -v codex >/dev/null || echo "Note: the Codex CLI (codex) isn't on PATH; Codex accounts need it." >&2
