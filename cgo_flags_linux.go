//go:build linux

package gosoem

/*
#cgo CFLAGS: -I./soem/install_linux/include
#cgo LDFLAGS: -L./soem/install_linux/lib -lsoem
#include <stdlib.h>
#include "soem/soem.h"
*/
import "C"
