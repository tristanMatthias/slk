package slack

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Slack shares a Socket Mode app's events out among its connections: with
// two slk windows open, each would get about half. So there's one
// connection per computer. The first window to start takes a lock and
// connects, and passes every event on to the other windows over a local
// socket; when it closes, another takes over.

// ListenShared is Listen, with the other slk windows that use dir.
func (c *Client) ListenShared(ctx context.Context, appToken, dir string, out chan<- Event) {
	_ = os.MkdirAll(dir, 0o700)
	lock, sock := filepath.Join(dir, "live.lock"), filepath.Join(dir, "live.sock")
	for ctx.Err() == nil {
		if unlock, ok := tryLock(lock); ok {
			c.lead(ctx, appToken, sock, out)
			unlock()
			return
		}
		follow(ctx, sock, out) // until the window with the connection goes
		select {
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
		}
	}
}

// lead holds the connection, and passes what comes to the other windows.
func (c *Client) lead(ctx context.Context, appToken, sock string, out chan<- Event) {
	_ = os.Remove(sock) // from a window that's gone
	ln, err := net.Listen("unix", sock)
	if err != nil { // no sharing, then: just this window
		c.Listen(ctx, appToken, out)
		return
	}
	defer func() { _ = os.Remove(sock) }()
	defer func() { _ = ln.Close() }()

	var (
		mu    sync.Mutex
		peers = map[net.Conn]*json.Encoder{}
		last  = Event{Type: "status"} // the connection's state, for windows that join
	)
	send := func(conn net.Conn, enc *json.Encoder, ev Event) bool {
		_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
		return enc.Encode(ev) == nil
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			enc := json.NewEncoder(conn)
			mu.Lock()
			if send(conn, enc, last) {
				peers[conn] = enc
			} else {
				_ = conn.Close()
			}
			mu.Unlock()
		}
	}()
	defer func() {
		mu.Lock()
		for conn := range peers {
			_ = conn.Close()
		}
		mu.Unlock()
	}()

	in := make(chan Event, 256)
	go c.Listen(ctx, appToken, in)
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-in:
			mu.Lock()
			if ev.Type == "status" {
				last = Event{Type: "status", Connected: ev.Connected}
			}
			for conn, enc := range peers {
				if !send(conn, enc, ev) { // stopped listening
					_ = conn.Close()
					delete(peers, conn)
				}
			}
			mu.Unlock()
			select {
			case out <- ev:
			case <-ctx.Done():
				return
			}
		}
	}
}

// follow takes the events the window with the connection passes on, until
// it goes.
func follow(ctx context.Context, sock string, out chan<- Event) {
	conn, err := net.Dial("unix", sock)
	if err != nil {
		return // it's starting up, or gone: try again
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	dec := json.NewDecoder(conn)
	up := false
	for {
		var ev Event
		if err := dec.Decode(&ev); err != nil {
			if up && ctx.Err() == nil { // it'll be back, from here or another window
				select {
				case out <- Event{Type: "status"}:
				case <-ctx.Done():
				}
			}
			return
		}
		if ev.Type == "status" {
			up = ev.Connected
		}
		select {
		case out <- ev:
		case <-ctx.Done():
			return
		}
	}
}
