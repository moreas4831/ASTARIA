@echo off
setlocal
set "ROOT=%~dp0.."
set "GOROOT=%ROOT%\.local\tools\go"
if not exist "%GOROOT%\bin\go.exe" goto installed
set "PATH=%GOROOT%\bin;%PATH%"
set "GOENV=off"
set "GOTOOLCHAIN=local"
set "GOPATH=%ROOT%\.local\cache\gopath"
set "GOMODCACHE=%ROOT%\.local\cache\modules"
set "GOCACHE=%ROOT%\.local\cache\build"
set "GOTMPDIR=%ROOT%\.local\cache\tmp"
set "APPDATA=%ROOT%\.local\cache\config"
if not exist "%GOTMPDIR%\" mkdir "%GOTMPDIR%"
if not exist "%GOTMPDIR%\" exit /b 1
"%GOROOT%\bin\go.exe" %*
exit /b %errorlevel%

:installed
rem Without a bundled SDK, use the Go installation on PATH.
set "GOROOT="
where go.exe >nul 2>nul
if errorlevel 1 (
    echo Go was not found. Install Go 1.27 or later from https://go.dev/dl/. 1>&2
    exit /b 1
)
go.exe %*
exit /b %errorlevel%
