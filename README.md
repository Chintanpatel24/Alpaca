# Alpaca

Portable, zero-install, offline terminal AI chat you can carry on a USB drive and run on **Linux** or **Windows** - **no admin / `sudo` permission required**.

Each binary (`dist/linux/alpaca` and `dist/windows/alpaca.exe`) is **one standalone file** with the `llama.cpp` inference engine built right inside it.

## Quick Start (USB / Any Folder)

Create any folder on your computer or USB drive and put **two things** inside it:
1. `alpaca` (Linux) or `alpaca.exe` (Windows) from `dist/`
2. Any `.gguf` model file (e.g. `qwen2.5-3.8b-instruct.gguf` or `Qwen2.5-3B-Instruct-Q4_K_M.gguf` - ~2 GB, fits easily on a 16 GB USB)

---

### Linux (No `sudo` needed)

1. Open your terminal in the folder containing `alpaca` and your `.gguf` model:
   ```bash
   chmod +x alpaca
   ./alpaca
   ```
   *(If you copied `alpaca` from a FAT32/exFAT USB drive, `chmod +x alpaca` restores execute permission without `sudo`.)*

2. Or start by partial model name (e.g. for `qwen2.5-3.8b-instruct.gguf`):
   ```bash
   ./alpaca run qwen 3.8
   ```

3. **Optional - run `alpaca` from any folder without `sudo`:**
   ```bash
   mkdir -p ~/.local/bin
   cp dist/linux/alpaca ~/.local/bin/alpaca
   chmod +x ~/.local/bin/alpaca
   ```
   Make sure `~/.local/bin` is in your `PATH`, then `cd` into any folder with a `.gguf` model and run:
   ```bash
   alpaca run qwen 3.8
   ```

4. **Headless OpenAI-compatible API & Tool-Calling Server (Port `7070`):**
   On Linux, `alpaca` enables `--jinja` automatically so any GGUF model with a tool-capable chat template (e.g. Qwen2.5, Llama 3.1+, Mistral) supports native OpenAI `tools` / `tool_calls`.
   Run in the folder containing your `.gguf` model (auto-detected):
   ```bash
   ./alpaca --serve -p 7070
   ```
   Or specify a model file or partial name explicitly:
   ```bash
   ./alpaca --serve -m your-model.gguf -p 7070
   ```
   This exposes an OpenAI-compatible endpoint at `http://127.0.0.1:7070/v1` (pass `--host 0.0.0.0` to bind all interfaces). You can test tool calling directly:
   ```bash
   curl -s http://127.0.0.1:7070/v1/chat/completions \
     -H "Content-Type: application/json" \
     -d '{
       "model": "alpaca",
       "messages": [{"role": "user", "content": "Read README.md"}],
       "tools": [{
         "type": "function",
         "function": {
           "name": "read",
           "description": "Read a file",
           "parameters": {
             "type": "object",
             "properties": {"path": {"type": "string"}},
             "required": ["path"]
           }
         }
       }],
       "temperature": 0.1
     }'
   ```

---

### Windows 

Two ready-to-use Windows builds are included in `dist/windows/` - **no installation needed**, just copy-paste to `D:\Alpaca\` (or any folder) with your `.gguf` model:

1. **`dist/windows/pre-unpacks/`** *(Go CLI + pre-unpacked `engine\`)*
   - Contains `alpaca.exe` (~5.6 MB), `start.bat`, and the `engine\` folder (`llama-server.exe` + `.dll`s) already unpacked so nothing is extracted to `%TEMP%`.
   - Double-click `start.bat` (auto-unblocks files without admin) or run `alpaca.exe run qwen 3.8` in CMD/PowerShell.
2. **`dist/windows/single-static/`** *(Single static native C++ `alpaca.exe`)*
   - One standalone `alpaca.exe` compiled statically with `llama.cpp` - **zero `.dll` files** and **zero `%TEMP%` extraction**.
   - Copy `alpaca.exe` + your `.gguf` model into `D:\Alpaca\` and double-click `alpaca.exe` or run `alpaca.exe run qwen 3.8` in CMD/PowerShell.

*(If Windows SmartScreen shows a prompt after downloading from GitHub, run `powershell -Command "Unblock-File *"` in that folder - no admin needed.)*

---

## Terminal Commands & Flags

```bash
alpaca                         # Auto-detect .gguf model in the folder
alpaca run <name or path>      # Match a model by partial name (e.g. "alpaca run qwen 3.8")
alpaca list                    # List .gguf models in this folder
alpaca --serve -p 7070         # Start headless OpenAI-compatible API server on port 7070
alpaca --ctx 4096 --threads 6  # Optional tuning flags
```

Inside chat:
- `/clear` - Clear conversation history
- `/system <text>` - Set a system prompt (`/system clear` to remove it)
- `/help` - Show commands
- `/exit` - Quit Alpaca

## Building from Source

Single-file self-contained binaries (downloads `llama.cpp` CPU binaries and embeds them):
```bash
chmod +x scripts/bundle.sh
./scripts/bundle.sh
```

Lightweight Go-only build (expects `llama-server` in the same folder or `PATH`):
```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/linux/alpaca .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o dist/windows/alpaca.exe .
```
