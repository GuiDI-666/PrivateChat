@echo off
chcp 65001 >nul
cd /d "%~dp0"
powershell -NoProfile -Command "if (Get-NetTCPConnection -LocalPort 8090 -State Listen -ErrorAction SilentlyContinue) { exit 0 } else { exit 1 }" >nul 2>&1
if errorlevel 1 (
  echo Starting PrivateChat Server ...
  start "PrivateChat Server" "%~dp0privatechat-server.exe" -listen 127.0.0.1:8090 -data "%~dp0data"
  timeout /t 1 /nobreak >nul
) else (
  echo PrivateChat Server is already running on port 8090.
)
if exist "%~dp0PrivateChat.exe" (
  start "" "%~dp0PrivateChat.exe"
) else (
  start http://127.0.0.1:8090
)
