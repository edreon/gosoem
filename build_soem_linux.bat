@echo off
setlocal
cd /d "%~dp0"

rem Cross-compile SOEM for linux arm64 from Windows. Requires Zig on PATH.

git submodule update --init soem
if errorlevel 1 exit /b 1

if not exist soem\build_linux mkdir soem\build_linux
if not exist soem\install_linux mkdir soem\install_linux

pushd soem\build_linux
cmake .. -DCMAKE_INSTALL_PREFIX=../install_linux -DCMAKE_SYSTEM_NAME=Linux -DCMAKE_SYSTEM_PROCESSOR=aarch64 "-DCMAKE_C_COMPILER=zig;cc;-target;aarch64-linux-gnu" -DCMAKE_TRY_COMPILE_TARGET_TYPE=STATIC_LIBRARY -DSOEM_BUILD_SAMPLES=OFF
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

if not exist soem\install_linux\include\soem\soem.h exit /b 1
if not exist soem\install_linux\lib\libsoem.a exit /b 1

echo SOEM installed to soem\install_linux
exit /b 0
