@echo off
rem GoLearn - start the local interactive Go tutor and open it in your browser.
rem Usage: double-click this file, or run  start.cmd -addr 127.0.0.1:4790  etc.
chcp 65001 >nul
cd /d "%~dp0"
if not exist "bin\golearn-web.exe" (
  echo 未找到 bin\golearn-web.exe，请先阅读 webapp\README.md 的「自行构建」一节。
  pause
  exit /b 1
)
"%~dp0bin\golearn-web.exe" -goroot "D:\xjh\go\go" -open %*
if errorlevel 1 pause
