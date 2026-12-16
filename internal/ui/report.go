package ui

import "sync/atomic"

// Whatever shows an error says so, as it's drawn: then `!` reports the one
// on screen, and a bug report has the last there was.
var (
	onScreen  atomic.Pointer[string] // this frame's; BeginFrame forgets it
	lastShown atomic.Pointer[string]
)

// ShowsError is said by what draws an error, every time it does.
func ShowsError(err string) {
	if err == "" {
		return
	}
	onScreen.Store(&err)
	lastShown.Store(&err)
}

// ErrorOnScreen is the error drawn in the last frame, if any.
func ErrorOnScreen() string {
	if e := onScreen.Load(); e != nil {
		return *e
	}
	return ""
}

// LastError is the last error shown at all, if any.
func LastError() string {
	if e := lastShown.Load(); e != nil {
		return *e
	}
	return ""
}
