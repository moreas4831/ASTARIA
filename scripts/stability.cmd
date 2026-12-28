@echo off
setlocal
pushd "%~dp0.." || exit /b 1
set "LLVM=%CD%\.local\tools\llvm-mingw-20261215-ucrt-x86_64\bin"
if exist "%LLVM%\clang.exe" (
    set "PATH=%LLVM%;%PATH%"
    set "CC=clang"
)
set "CGO_ENABLED=1"
echo Checking for data races...
call scripts\go.cmd test -race -count=1 -timeout=180s ./... || goto failed
echo Repeating stability tests at 1, 2 and 8 logical processors...
call scripts\go.cmd test -race -run TestStability -count=40 -cpu=1,2,8 -shuffle=on -timeout=180s ./cmd/astaria ./internal/vm || goto failed
echo Measuring ASTARIA workloads without race instrumentation...
set "CGO_ENABLED=0"
call scripts\go.cmd test ./internal/vm "-run=^$" -bench BenchmarkWorkloads -benchmem -benchtime=300ms -count=3 -cpu=2 || goto failed
echo ASTARIA stability checks passed.
popd
exit /b 0

:failed
echo ASTARIA stability checks failed. 1>&2
popd
exit /b 1
