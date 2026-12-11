# Automated Agent Setup: Portable Windows Ollama USB

Plug your USB drive into your Linux machine, then paste the prompt below into your AI coding agent (e.g. Antigravity, Claude Code, etc.) so it sets up the entire portable Windows Ollama USB for you automatically.

---

## Copy-Paste Prompt for Your Agent

```text
I attached a USB drive to my machine. Please set up a portable, offline Windows Ollama folder on it so I can copy-paste it to D:\Ollama\ (or run from USB) on any Windows 11 PC without admin rights or Smart App Control blocking it:

1. Find my mounted USB drive (e.g. via `lsblk -o NAME,SIZE,FSTYPE,MOUNTPOINT,LABEL` and `/run/media/$USER/`). Confirm it has enough free space.
2. Create `<USB>/Ollama/bin` and `<USB>/Ollama/models`.
3. Fetch the latest `ollama-windows-amd64.zip` release from https://api.github.com/repos/ollama/ollama/releases/latest and extract it into `<USB>/Ollama/bin/`.
4. Using local `ollama` (with `OLLAMA_MODELS=<USB>/Ollama/models` and a temporary `OLLAMA_HOST=127.0.0.1:11499` `ollama serve`), pull `qwen2.5:0.5b` (or ask me if I want `qwen2.5:1.5b` / `qwen2.5:3b`) onto the USB, then stop the temporary server.
5. Create `<USB>/Ollama/chat.bat` (setting `OLLAMA_MODELS=%~dp0models` and `OLLAMA_HOST=127.0.0.1:11435`, starting `bin\ollama.exe serve`, waiting until `bin\ollama.exe list` succeeds, and running `bin\ollama.exe run qwen2.5:0.5b`) plus a short `README.txt`.
6. Run `sync` and verify the folder layout and free space so I can safely eject the USB.
```

---

## Reference Steps (for the Agent)

1. **Detect USB mount:**
   ```bash
   lsblk -o NAME,SIZE,FSTYPE,MOUNTPOINT,LABEL
   ls -la /run/media/"$USER"/
   ```
2. **Download & extract signed Windows Ollama:**
   ```bash
   USB_DIR="/run/media/$USER/<USB_LABEL>"
   mkdir -p "$USB_DIR/Ollama/bin" "$USB_DIR/Ollama/models"
   WIN_URL="$(curl -fsSL https://api.github.com/repos/ollama/ollama/releases/latest | python3 -c "import json,sys; d=json.load(sys.stdin); print(next(a['browser_download_url'] for a in d.get('assets',[]) if 'windows-amd64.zip' in a['name']))")"
   curl -fsSL "$WIN_URL" -o /tmp/ollama-win.zip
   unzip -q -o /tmp/ollama-win.zip -d "$USB_DIR/Ollama/bin"
   rm -f /tmp/ollama-win.zip
   ```
3. **Pull model onto USB:**
   ```bash
   OLLAMA_MODELS="$USB_DIR/Ollama/models" OLLAMA_HOST=127.0.0.1:11499 ollama serve >/tmp/ollama-usb-serve.log 2>&1 &
   SERVE_PID=$!
   trap "kill $SERVE_PID 2>/dev/null || true" EXIT
   sleep 3
   OLLAMA_HOST=127.0.0.1:11499 ollama pull qwen2.5:0.5b
   ```
4. **Write `chat.bat`** (see [chat.bat](chat.bat)) and run `sync`.
