#!/bin/sh
set -e
cd "$(dirname "$0")"

git submodule update --init soem

mkdir -p soem/build_linux soem/install_linux

(
  cd soem/build_linux
  cmake .. -DCMAKE_INSTALL_PREFIX=../install_linux
  make install
)

test -f soem/install_linux/include/soem/soem.h
test -f soem/install_linux/lib/libsoem.a

echo "SOEM installed to soem/install_linux"
