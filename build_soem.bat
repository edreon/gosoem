@echo off
setlocal
cd /d "%~dp0"

rem Build SOEM for Windows. Requires Zig and Ninja on PATH.

git submodule update --init soem
if errorlevel 1 exit /b 1

if not exist soem\build_windows mkdir soem\build_windows
if not exist soem\install_windows mkdir soem\install_windows

pushd soem\build_windows
cmake .. -DCMAKE_INSTALL_PREFIX=../install_windows -G Ninja -DCMAKE_SYSTEM_NAME=Windows -DCMAKE_SYSTEM_PROCESSOR=AMD64 "-DCMAKE_C_COMPILER=zig;cc;-target;x86_64-windows-gnu" -DCMAKE_SIZEOF_VOID_P=8 -DCMAKE_TRY_COMPILE_TARGET_TYPE=STATIC_LIBRARY -DSOEM_BUILD_SAMPLES=OFF
if errorlevel 1 (
  popd
  exit /b 1
)
cmake --build . --target install
if errorlevel 1 (
  popd
  exit /b 1
)
popd

if not exist soem\install_windows\include\soem\soem.h exit /b 1
if not exist soem\install_windows\lib\libsoem.a exit /b 1

echo SOEM installed to soem\install_windows
exit /b 0
