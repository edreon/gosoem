//go:build windows

package gosoem

/*
#cgo CFLAGS: -I./soem/install_windows/include -I./soem/oshw/win32/wpcap/Include
#cgo LDFLAGS: -L./soem/install_windows/lib -L./soem/oshw/win32/wpcap/Lib/x64 -lsoem -lucrt -lwpcap -lpacket -lws2_32 -lwinmm -lkernel32 -luser32 -lgdi32 -lwinspool -lshell32 -lole32 -loleaut32 -luuid -lcomdlg32 -ladvapi32
#include <stdlib.h>
#include "soem/soem.h"
*/
import "C"
