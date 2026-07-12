//go:build windows && cgo

package main

/*
#cgo LDFLAGS: -lole32 -luuid
#include <stdlib.h>
#include "process_loopback_windows.h"
*/
import "C"

import (
	"fmt"
	"os"
	"runtime/cgo"
	"unsafe"
)

type processLoopbackCapture struct {
	native *C.LBProcessLoopback
	handle cgo.Handle
}

func startProcessLoopbackCapture(sink func([]byte)) (*processLoopbackCapture, error) {
	handle := cgo.NewHandle(sink)
	var code C.long
	native := C.lb_process_loopback_start(C.uint32_t(os.Getpid()), C.uintptr_t(handle), &code)
	if native == nil {
		handle.Delete()
		return nil, fmt.Errorf("启动排除本进程的 WASAPI 回采失败 (HRESULT 0x%08X)", uint32(code))
	}
	return &processLoopbackCapture{native: native, handle: handle}, nil
}

func (c *processLoopbackCapture) Stop() {
	if c == nil || c.native == nil {
		return
	}
	C.lb_process_loopback_stop(c.native)
	c.native = nil
	c.handle.Delete()
}

//export liveBuddyProcessLoopbackData
func liveBuddyProcessLoopbackData(token C.uintptr_t, data *C.uchar, size C.int, silent C.int) {
	if size <= 0 {
		return
	}
	sink, ok := cgo.Handle(token).Value().(func([]byte))
	if !ok {
		return
	}
	if silent != 0 || data == nil {
		sink(make([]byte, int(size)))
		return
	}
	sink(C.GoBytes(unsafe.Pointer(data), size))
}
