//go:build !unix

package slack

// tryLock always takes it: no sharing of the socket here.
func tryLock(string) (func(), bool) { return func() {}, true }
