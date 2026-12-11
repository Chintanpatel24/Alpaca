# Portable Offline Ollama USB for Windows (No Admin / Works with Smart App Control)

Carry a complete, offline local AI chat setup on a USB drive (16 GB+) and run it on any Windows PC — **without installation, without internet, and without an admin password**.

## Why this works on locked-down Windows 11 PCs

On Windows 11, **Smart App Control** blocks unsigned `.exe` and `.dll` files. Official `ollama-windows-amd64.zip` binaries are **digitally signed by Ollama**, so Windows trusts and runs them even on standard (non-admin) accounts.

---

## Folder Layout on Your USB

```text
USB:\Ollama\
├── bin\            (extracted from ollama-windows-amd64.zip)
│   ├── ollama.exe
│   └── ... (.dlls & libs)
├── models\         (offline model weights pulled via OLLAMA_MODELS)
├── chat.bat        (double-click to start offline chat)
└── README.txt
```

---

## Step-by-Step Setup

### 1. Format / Check Your USB Drive
- Use **exFAT** (recommended) or **NTFS** so multi-gigabyte model files fit cleanly (FAT32 has a 4 GB per-file limit).

### 2. Download Signed Ollama for Windows
1. Download `ollama-windows-amd64.zip` from [Ollama GitHub Releases](https://github.com/ollama/ollama/releases/latest).
2. Extract it into `USB:\Ollama\bin\` so `USB:\Ollama\bin\ollama.exe` exists.

### 3. Download an Offline Model onto the USB (once, with internet)
Open **CMD** in `USB:\Ollama\` and run:
```cmd
set OLLAMA_MODELS=%cd%\models
set OLLAMA_HOST=127.0.0.1:11435
start "" /B bin\ollama.exe serve
timeout /t 3 >nul
bin\ollama.exe pull qwen2.5:0.5b
```
*(You can swap `qwen2.5:0.5b` (~397 MB) for `qwen2.5:1.5b` (~986 MB) or `qwen2.5:3b` (~1.9 GB) depending on your USB size and PC RAM.)*

### 4. Add `chat.bat`
Copy [chat.bat](chat.bat) into `USB:\Ollama\chat.bat`:
```bat
@echo off
setlocal
cd /d "%~dp0"
set "OLLAMA_MODELS=%~dp0models"
set "OLLAMA_HOST=127.0.0.1:11435"

set "MODEL=%~1"
if "%MODEL%"=="" set "MODEL=qwen2.5:0.5b"

echo Starting local Ollama server...
start "" /B "%~dp0bin\ollama.exe" serve >nul 2>&1

:waitloop
timeout /t 1 /nobreak >nul
"%~dp0bin\ollama.exe" list >nul 2>&1
if errorlevel 1 goto waitloop

echo.
echo Starting chat with %MODEL% (offline)...
"%~dp0bin\ollama.exe" run %MODEL%
if errorlevel 1 pause
```

### 5. Use Offline on Any Windows PC
1. Plug in the USB (or copy the `Ollama` folder to `D:\Ollama\` for faster loading).
2. Double-click **`chat.bat`** — or run `chat.bat` in CMD (`chat.bat qwen2.5:1.5b` to pick a specific model).
3. Chat completely offline with no install and no admin prompt.
