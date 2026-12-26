package testaddr_test

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/testaddr"
)

func TestFree(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for range 100 {
		at := testaddr.Free(t)
		if seen[at] {
			t.Fatalf("%s is given twice", at)
		}
		seen[at] = true
		for range 2 { // down, up, down, up
			l := testaddr.Listen(t, at)
			if err := l.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
