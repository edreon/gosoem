@echo off
setlocal
cd /d "%~dp0"

rem Cross-compile SOEM for linux arm64 from Windows. Requires Zig and Ninja on PATH.

git submodule update --init soem
if errorlevel 1 exit /b 1

if not exist soem\build_linux mkdir soem\build_linux
if not exist soem\install_linux mkdir soem\install_linux

rem CMake stores "zig;ar" as one token. cmd.exe then runs "zig" with
rem command ";ar". Wrappers are real programs CMake can invoke.
set "ZIG_AR=%~dp0zig-ar.cmd"
set "ZIG_RANLIB=%~dp0zig-ranlib.cmd"
set "ZIG_AR=%ZIG_AR:\=/%"
set "ZIG_RANLIB=%ZIG_RANLIB:\=/%"

pushd soem\build_linux
cmake .. -DCMAKE_INSTALL_PREFIX=../install_linux -G Ninja -DCMAKE_SYSTEM_NAME=Linux -DCMAKE_SYSTEM_PROCESSOR=aarch64 "-DCMAKE_C_COMPILER=zig;cc;-target;aarch64-linux-gnu" "-DCMAKE_AR=%ZIG_AR%" "-DCMAKE_RANLIB=%ZIG_RANLIB%" -DCMAKE_TRY_COMPILE_TARGET_TYPE=STATIC_LIBRARY -DSOEM_BUILD_SAMPLES=OFF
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
