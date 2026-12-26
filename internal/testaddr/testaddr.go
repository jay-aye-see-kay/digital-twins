// Package testaddr gives a test an address that it can stop and start listening
// on, for a consumer that is down at first or in between.
package testaddr

import (
	"errors"
	"net"
	"os"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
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

// Listen is a listener on an address of Free's that the test may just have
// stopped listening on. A process that another test is starting has a copy of
// every open socket from its fork until its exec, a few milliseconds on a busy
// machine, and the address is in use until then, so Listen tries again.
func Listen(t *testing.T, at string) net.Listener {
	t.Helper()
	const every, tries = 10 * time.Millisecond, 500
	var err error
	for range tries {
		var l net.Listener
		if l, err = new(net.ListenConfig).Listen(t.Context(), "tcp", at); err == nil {
			return l
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			break
		}
		time.Sleep(every) //nolint:forbidigo // the machine is waited for, not the twin
	}
	t.Fatal(err)
	return nil
}
