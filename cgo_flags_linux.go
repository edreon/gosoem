//go:build linux
// +build linux

package gosoem

/*
#cgo CFLAGS: -I${SRCDIR}/soem/install_linux/include
#cgo LDFLAGS: -L${SRCDIR}/soem/install_linux/lib -lsoem
#include <stdlib.h>
#include "soem/soem.h"
*/
import "C"
