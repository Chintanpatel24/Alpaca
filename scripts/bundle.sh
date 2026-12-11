#!/usr/bin/env bash
set -euo pipefail

# Downloads official llama.cpp release binaries for Linux & Windows (x64 CPU)
# and builds single-file self-contained `alpaca` and `alpaca.exe` binaries
# with the inference engine and its shared libraries embedded inside.

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ASSETS_LINUX="$ROOT_DIR/internal/engine/assets/linux"
ASSETS_WIN="$ROOT_DIR/internal/engine/assets/windows"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

rm -rf "$ASSETS_LINUX" "$ASSETS_WIN"
mkdir -p "$ASSETS_LINUX" "$ASSETS_WIN" "$ROOT_DIR/dist/linux" "$ROOT_DIR/dist/windows"

echo "Fetching latest llama.cpp release metadata..."
RELEASES_JSON="$TMP_DIR/releases.json"
curl -fsSL "https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=10" -o "$RELEASES_JSON"

read -r LINUX_URL WIN_URL < <(python3 -c '
import json, sys
releases = json.load(open(sys.argv[1]))
linux_url = ""
win_url = ""
for r in releases:
    for a in r.get("assets", []):
        n = a["name"]
        if not linux_url and "bin-ubuntu-x64." in n and (n.endswith(".tar.gz") or n.endswith(".zip")):
            linux_url = a["browser_download_url"]
        if not win_url and "bin-win-cpu-x64." in n and n.endswith(".zip"):
            win_url = a["browser_download_url"]
    if linux_url and win_url:
        break
print(linux_url, win_url)
' "$RELEASES_JSON")

if [[ -z "$LINUX_URL" || -z "$WIN_URL" ]]; then
    echo "Could not find Linux or Windows CPU x64 release assets automatically." >&2
    exit 1
fi

echo "Downloading Linux engine: $LINUX_URL"
curl -fsSL "$LINUX_URL" -o "$TMP_DIR/linux.pkg"
mkdir -p "$TMP_DIR/linux_unpack"
if [[ "$LINUX_URL" == *.tar.gz ]]; then
    tar -xzf "$TMP_DIR/linux.pkg" -C "$TMP_DIR/linux_unpack"
else
    unzip -q "$TMP_DIR/linux.pkg" -d "$TMP_DIR/linux_unpack"
fi
LINUX_SERVER="$(find "$TMP_DIR/linux_unpack" -type f -name 'llama-server' | head -n1)"
LINUX_DIR="$(dirname "$LINUX_SERVER")"
cp "$LINUX_SERVER" "$ASSETS_LINUX/llama-server"
chmod +x "$ASSETS_LINUX/llama-server"
find "$LINUX_DIR" -maxdepth 1 \( -type f -o -type l \) -name '*.so*' -exec cp -L {} "$ASSETS_LINUX/" \;

echo "Downloading Windows engine: $WIN_URL"
curl -fsSL "$WIN_URL" -o "$TMP_DIR/win.zip"
mkdir -p "$TMP_DIR/win_unpack"
unzip -q "$TMP_DIR/win.zip" -d "$TMP_DIR/win_unpack"
WIN_SERVER="$(find "$TMP_DIR/win_unpack" -type f -name 'llama-server.exe' | head -n1)"
WIN_DIR="$(dirname "$WIN_SERVER")"
cp "$WIN_SERVER" "$ASSETS_WIN/llama-server.exe"
find "$WIN_DIR" -maxdepth 1 -type f -name '*.dll' -exec cp {} "$ASSETS_WIN/" \;

echo "Building Linux single-file binary and Windows pre-unpacks folder..."
cd "$ROOT_DIR"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags embed -ldflags="-s -w" -o dist/linux/alpaca .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o dist/windows/pre-unpacks/alpaca.exe .
rm -rf "$ROOT_DIR/dist/windows/pre-unpacks/engine"
mkdir -p "$ROOT_DIR/dist/windows/pre-unpacks/engine"
cp "$ASSETS_WIN"/* "$ROOT_DIR/dist/windows/pre-unpacks/engine/"

echo "Done!"
ls -lh dist/linux/alpaca dist/windows/pre-unpacks/alpaca.exe
