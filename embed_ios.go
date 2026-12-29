//go:build cgo

package main

import "C"

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"
)

// iOS does not let an app start a program, so the iPhone app links afv and runs the bridge
// inside itself, over two pipes. Closing the first one ends it.

var dialing = dial

//export afv_bridge
func afv_bridge(in, out C.int, home *C.char) {
	r, w := os.NewFile(uintptr(in), "in"), os.NewFile(uintptr(out), "out")
	dir := filepath.Join(C.GoString(home), "afv")
	ctx, cancel := context.WithCancel(context.Background())
	a := &app{
		paths: paths{key: filepath.Join(dir, "key"), store: filepath.Join(dir, "store"), lock: filepath.Join(dir, "lock")},
		stdin: r, stdout: io.Discard, stderr: new(bytes.Buffer), dial: dialing, now: time.Now,
	}
	a.bridge(ctx, untilClosed{r, cancel}, w)
	cancel()
	r.Close()
	w.Close()
	debug.FreeOSMemory() // drops what the bridge had decrypted
}

// untilClosed gives up on running requests once the app has closed its end.
type untilClosed struct {
	io.Reader
	closed func()
}

func (u untilClosed) Read(p []byte) (int, error) {
	n, err := u.Reader.Read(p)
	if err != nil {
		u.closed()
	}
	return n, err
}
