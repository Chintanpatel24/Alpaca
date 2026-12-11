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
