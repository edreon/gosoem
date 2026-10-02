@echo off
setlocal
cd /d "%~dp0"

git submodule update --init soem
if errorlevel 1 exit /b 1

if not exist soem\build_windows mkdir soem\build_windows
if not exist soem\install_windows mkdir soem\install_windows

pushd soem\build_windows
cmake .. -DCMAKE_INSTALL_PREFIX=../install_windows -G "MinGW Makefiles"
if errorlevel 1 (
  popd
  exit /b 1
)
mingw32-make.exe install
if errorlevel 1 (
  popd
  exit /b 1
)
popd

if not exist soem\install_windows\include\soem\soem.h exit /b 1
if not exist soem\install_windows\lib\libsoem.a exit /b 1

echo SOEM installed to soem\install_windows
exit /b 0
