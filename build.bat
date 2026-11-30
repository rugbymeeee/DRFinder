@echo off
rem Double-cliquez ce fichier pour compiler DRFinder (voir build.ps1).
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0build.ps1" %*
echo.
pause
