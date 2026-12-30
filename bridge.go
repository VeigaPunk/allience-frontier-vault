package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"
)

// The Android app starts `afv bridge` and talks to it over stdin and stdout, one JSON object
// per line. The first line is the hello; every later one is a request, answered in any order.
// The process ends when its input closes, and with it everything it had decrypted.

// lastChange is how long a change that is already on its way to 1Password may take after the input closed.
const lastChange = 15 * time.Second

type hello struct {
	Key string `json:"key"` // 64 hex digits; used instead of the key file and never written
}

type request struct {
	ID    int      `json:"id"`
	Args  []string `json:"args"`
	Stdin string   `json:"stdin"`
}

type response struct {
	ID   int    `json:"id"`
	Code int    `json:"code"`
	Out  string `json:"out"`
	Err  string `json:"err"`
}

func (a *app) bridge(ctx context.Context, in io.Reader, out io.Writer) error {
	dec := json.NewDecoder(bufio.NewReader(in))
	var h hello
	if err := dec.Decode(&h); err != nil {
		return err
	}
	key, err := hex.DecodeString(h.Key)
	if err != nil || len(key) != 32 {
		return fail(exitUsage, "the bridge needs a key")
	}
	var mu, writeMu sync.Mutex
	var running sync.WaitGroup
	defer running.Wait()
	changing, abort := context.WithCancel(ctx)
	ctx, cancel := context.WithCancel(ctx)
	defer func() { // deferred after Wait, so it runs first on EOF and cancels in-flight calls
		cancel()
		time.AfterFunc(lastChange, abort)
	}()
	enc := json.NewEncoder(out)
	for {
		var q request
		if err := dec.Decode(&q); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		running.Go(func() {
			if writeCommand(q.Args) { // writers queue here; reads never touch writeMu or lockStore
				writeMu.Lock()
				defer writeMu.Unlock()
			}
			ctx := ctx
			if ctx.Err() == nil && len(q.Args) > 0 && (q.Args[0] == "set" || q.Args[0] == "new-login") {
				ctx = changing // locking the app must not cut a save in half
			}
			r := a.answer(ctx, key, q)
			mu.Lock()
			defer mu.Unlock()
			enc.Encode(r)
		})
	}
}

func writeCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "login", "pull", "set", "new-login", "logout":
		return true
	}
	return false
}

func (a *app) answer(ctx context.Context, key []byte, q request) response {
	if err := ctx.Err(); err != nil { // cancelled while queued on writeMu
		return response{q.ID, exitFailure, "", "afv: cancelled"}
	}
	if len(q.Args) > 0 && q.Args[0] == "run" {
		return response{q.ID, exitUsage, "", "afv: run is not available in the app"}
	}
	r, w, err := os.Pipe()
	if err != nil {
		return response{q.ID, exitFailure, "", "afv: " + err.Error()}
	}
	defer r.Close()
	go func() {
		io.WriteString(w, q.Stdin)
		w.Close()
	}()
	var out, errOut bytes.Buffer
	one := *a
	one.paths.memKey = key
	one.stdin, one.stdout, one.stderr = r, &out, &errOut
	code := one.main(ctx, q.Args)
	return response{q.ID, code, out.String(), errOut.String()}
}
