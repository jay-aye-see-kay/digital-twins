package signed_test

import (
	"encoding/hex"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/signed"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func TestAKeyIsItsSeedsAndItsNames(t *testing.T) {
	t.Parallel()
	random := rng.New(1)
	k := signed.NewKey(random, "films")
	mac := k.Sign("a cat")
	if !k.Good("a cat", mac) || k.Good("a dog", mac) || k.Good("a cat", mac[1:]) || k.Good("a cat", nil) {
		t.Error("a signature isn't its text's alone")
	}
	random.Uint64() // what else was drawn makes no difference
	if !signed.NewKey(random, "films").Good("a cat", mac) || !signed.NewKey(rng.New(1), "films").Good("a cat", mac) {
		t.Error("the same seed and name make another key")
	}
	if signed.NewKey(rng.New(2), "films").Good("a cat", mac) || signed.NewKey(random, "logs").Good("a cat", mac) {
		t.Error("another seed or name makes the same key")
	}
	// An address that was given out is good in a later version too.
	if got, want := hex.EncodeToString(mac), "7dcaba833dcfd3cfd1188b3adbccaf5fdeb9c44956044a80fb6ff6ed084c80f2"; got != want {
		t.Errorf("signed %s, want %s", got, want)
	}
}
