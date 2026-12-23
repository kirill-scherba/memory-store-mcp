// Copyright 2026 Kirill Scherba. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package memory

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// freeAddr asks the kernel for a free port and gives it back for the test to bind.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("free port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// listening reports whether something accepts connections on addr.
func listening(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// waitListening waits until the transport answers, which is what a host (AnyText) does before it
// tells the agent that memory exists.
func waitListening(t *testing.T, addr string) bool {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if listening(addr) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// waitGone waits until nothing accepts connections on addr.
func waitGone(t *testing.T, addr string, within time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if !listening(addr) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// postMCP sends one JSON-RPC message to the memory endpoint and returns the raw body.
func postMCP(t *testing.T, addr, body string) string {
	t.Helper()
	resp, err := http.Post("http://"+addr+"/mcp", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 1<<16)
	n, _ := resp.Body.Read(buf)
	return string(buf[:n])
}

// TestRunHTTPKeepsNoListenerWhenCancelledEarly guards the failure of 23.12.2026: the transport was
// started in a goroutine and the store was closed as soon as Run returned; when the cancellation
// arrived before that goroutine had created its http.Server, Shutdown closed nothing, the listener
// came up afterwards and served a closed database for hours. A cancelled context must leave no
// listener behind, whatever the timing.
func TestRunHTTPKeepsNoListenerWhenCancelledEarly(t *testing.T) {
	const rounds = 10
	zombies := 0
	for i := 0; i < rounds; i++ {
		addr := freeAddr(t)
		db := filepath.Join(t.TempDir(), "memory.db")

		ctx, cancel := context.WithCancel(context.Background())
		cancel() // the cancellation arrives before the transport exists

		runDone := make(chan error, 1)
		go func() { runDone <- Run(ctx, Options{DBPath: db, HTTPAddr: addr, TimelineRetention: time.Hour}) }()

		select {
		case <-runDone:
		case <-time.After(30 * time.Second):
			t.Fatalf("round %d: Run did not return after its context was cancelled", i)
		}

		// The store is closed now; a listener that still accepts connections has nothing to serve.
		if !waitGone(t, addr, 500*time.Millisecond) {
			zombies++
			// Give the zombie a chance to go away so the next round gets a clean port.
			_ = waitGone(t, addr, time.Second)
		}
	}
	if zombies > 0 {
		t.Fatalf("%d of %d servers kept listening after Run returned: the transport outlives its store",
			zombies, rounds)
	}
}

// TestRunHTTPStopsOnCancel is the ordinary path: a running memory answers, the context is cancelled,
// and Run returns only after the transport is gone.
func TestRunHTTPStopsOnCancel(t *testing.T) {
	addr := freeAddr(t)
	db := filepath.Join(t.TempDir(), "memory.db")

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() { runDone <- Run(ctx, Options{DBPath: db, HTTPAddr: addr, TimelineRetention: time.Hour}) }()

	if !waitListening(t, addr) {
		cancel()
		t.Fatal("the memory transport never started listening")
	}

	// The database answers before the cancellation, which is what a healthy server does.
	body := postMCP(t, addr, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if !strings.Contains(body, "memory_get") {
		t.Fatalf("tools/list did not answer with tools: %q", truncate(body, 300))
	}

	cancel()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("Run returned %v, want nil after a clean shutdown", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Run did not return after its context was cancelled")
	}

	if !waitGone(t, addr, time.Second) {
		t.Fatal("the transport still listens after Run returned")
	}
}

// TestMemoryPingTouchesTheStore: the health probe of a host must ask the database, not the tool list.
func TestMemoryPingTouchesTheStore(t *testing.T) {
	addr := freeAddr(t)
	db := filepath.Join(t.TempDir(), "memory.db")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDone := make(chan error, 1)
	go func() { runDone <- Run(ctx, Options{DBPath: db, HTTPAddr: addr, TimelineRetention: time.Hour}) }()
	defer func() {
		cancel()
		select {
		case <-runDone:
		case <-time.After(30 * time.Second):
			t.Error("Run did not stop")
		}
	}()

	if !waitListening(t, addr) {
		t.Fatal("the memory transport never started listening")
	}

	body := postMCP(t, addr, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"memory_ping","arguments":{}}}`)
	if strings.Contains(body, `"isError":true`) {
		t.Fatalf("memory_ping reports an error on a healthy store: %q", truncate(body, 300))
	}
	if !strings.Contains(body, "ok") {
		t.Fatalf("memory_ping did not answer ok: %q", truncate(body, 300))
	}
}
