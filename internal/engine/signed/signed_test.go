package signed_test

import (
	"encoding/base64"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/signed"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func TestAKeyIsItsSeedsAndItsNames(t *testing.T) {
	t.Parallel()
	key := func(random *rng.Source, name string) signed.Key {
		return signed.NewKey(random, name, base64.RawURLEncoding)
	}
	random := rng.New(1)
	k := key(random, "films")
	mac := k.Sign("a cat")
	if !k.Good("a cat", mac) || k.Good("a dog", mac) || k.Good("a cat", mac[1:]) || k.Good("a cat", "") {
		t.Error("a signature isn't its text's alone")
	}
	random.Uint64() // what else was drawn makes no difference
	if !key(random, "films").Good("a cat", mac) || !key(rng.New(1), "films").Good("a cat", mac) {
		t.Error("the same seed and name make another key")
	}
	if key(rng.New(2), "films").Good("a cat", mac) || key(random, "logs").Good("a cat", mac) {
		t.Error("another seed or name makes the same key")
	}
	// The last letter stands for four bits, and has room for six.
	same := mac[:len(mac)-1] + string(mac[len(mac)-1]+1)
	one, err := base64.RawURLEncoding.DecodeString(mac)
	two, err2 := base64.RawURLEncoding.DecodeString(same)
	if err != nil || err2 != nil || string(one) != string(two) || k.Good("a cat", same) {
		t.Errorf("%s is taken for %s", same, mac)
	}
	// An address that was given out is good in a later version too.
	if got, want := mac, "fcq6gz3P08_RGIs628yvX965xElWBEqA-2_27QhMgPI"; got != want {
		t.Errorf("signed %s, want %s", got, want)
	}
}
