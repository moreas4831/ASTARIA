@echo off
setlocal
pushd "%~dp0.." || exit /b 1
call scripts\go.cmd test -count=1 ./... || goto failed
call scripts\go.cmd vet ./... || goto failed
call scripts\go.cmd build -trimpath -o bin\astaria.exe ./cmd/astaria || goto failed
set "astaria=%CD%\bin\astaria.exe"
set "programs=cmd\astaria\testdata\programs"
"%astaria%" --version || goto failed
for %%F in (hello fizzbuzz calculator\main meeting\main inquiry\main) do (
    "%astaria%" run "%programs%\%%F.astr" || goto failed
)
for %%F in (CheckReply meeting\Decide inquiry\ClassifyInquiry) do (
    "%astaria%" test "%programs%\%%F.astr" || goto failed
)
"%astaria%" test %programs%\Withdraw.astr || goto failed
"%astaria%" run %programs%\merge-sort\main.astr || goto failed
"%astaria%" run %programs%\orders.astr || goto failed
call :inFolder words || goto failed
call :inFolder multi-file || goto failed
echo ASTARIA verification passed.
popd
exit /b 0

:inFolder
pushd "%programs%\%1" || exit /b 1
"%astaria%" run main.astr
set "status=%errorlevel%"
popd
exit /b %status%

:failed
echo ASTARIA verification failed. 1>&2
popd
exit /b 1
