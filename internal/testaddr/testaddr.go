// Package testaddr gives a test an address that it can stop and start listening
// on, for a consumer that is down at first or in between.
package testaddr

import (
	"net"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
)

// The ports given are from first up, below those that Linux (32768) and macOS
// (49152) give to whoever asks for any port: one of those would be somebody
// else's by the time the test listens on it again.
const (
	first = 20000
	count = 12000
	// apart is how far from each other two processes start: more than one's tests ask for.
	apart = 64
)

var given atomic.Int64 //nolint:gochecknoglobals // one process's tests share its ports

// Free is an address of this machine alone that nothing listens on, on ::1 if
// there is one. No other call in the process gives it again.
func Free(t *testing.T) string {
	t.Helper()
	host := "127.0.0.1"
	if l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "[::1]:0"); err == nil {
		host = "::1"
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for range count {
		port := first + (int64(os.Getpid())*apart+given.Add(1))%count
		at := net.JoinHostPort(host, strconv.FormatInt(port, 10))
		l, err := new(net.ListenConfig).Listen(t.Context(), "tcp", at)
		if err != nil {
			continue // taken
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		return at
	}
	t.Fatal("no port is free")
	return ""
}
