// Package appkey makes a GitHub App's RSA key pair deterministically from a
// name (card 081). The twin never sees a real App key: a story registers an
// App with the public half of a key made here, and a test (or a consumer, from
// the PEM file the base world ships) signs the App's JWTs with the private
// half. The same name always gives the same key, on any machine, so worlds and
// recordings stay byte for byte the same.
//
// The primes come from the twin's seeded source (internal/rng), seeded by a
// hash of the name, and are tested with math/big's Miller-Rabin and
// Baillie-PSW. crypto/rsa's GenerateKey can't be used: it ignores the random
// reader it is given and always draws from the system's (Go 1.26). These are
// fixtures, never credentials: anyone who knows the name has the key.
package appkey

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"hash/fnv"
	"math/big"
	"sync"

	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Bits is the size of a key's modulus: GitHub's App keys are 2048-bit.
const Bits = 2048

// ErrKey means a PEM block isn't an RSA public key.
var ErrKey = errors.New("not an RSA public key")

// made are the keys For has made, so a story told many times in a test run
// makes each once. A key is never changed once made.
var made = struct { //nolint:gochecknoglobals // a memo of derived keys, guarded by its mutex
	sync.Mutex
	keys map[string]*rsa.PrivateKey
}{keys: map[string]*rsa.PrivateKey{}}

// For is the key pair for name, the same every time.
func For(name string) *rsa.PrivateKey {
	made.Lock()
	defer made.Unlock()
	if k, ok := made.keys[name]; ok {
		return k
	}
	k := generate(name)
	made.keys[name] = k
	return k
}

func generate(name string) *rsa.PrivateKey {
	h := fnv.New64a()
	_, _ = h.Write([]byte("appkey:" + name)) // a hash's Write never fails
	src := rng.New(h.Sum64())
	e := big.NewInt(65537)
	one := big.NewInt(1)
	for {
		p, q := prime(src, Bits/2), prime(src, Bits/2)
		if p.Cmp(q) == 0 {
			continue
		}
		n := new(big.Int).Mul(p, q)
		if n.BitLen() != Bits {
			continue
		}
		phi := new(big.Int).Mul(new(big.Int).Sub(p, one), new(big.Int).Sub(q, one))
		d := new(big.Int).ModInverse(e, phi)
		if d == nil {
			continue
		}
		k := &rsa.PrivateKey{D: d, Primes: []*big.Int{p, q}}
		k.N, k.E = n, int(e.Int64())
		k.Precompute()
		if k.Validate() != nil {
			continue
		}
		return k
	}
}

// smallPrimes sieve candidates before the expensive tests.
func smallPrimes() []uint64 {
	var out []uint64
	for n := uint64(3); n < 2000; n += 2 {
		isPrime := true
		for _, p := range out {
			if p*p > n {
				break
			}
			if n%p == 0 {
				isPrime = false
				break
			}
		}
		if isPrime {
			out = append(out, n)
		}
	}
	return out
}

// prime draws odd numbers of exactly bits bits, with the top two bits set
// (so a product of two has the full size), until one is prime.
func prime(src *rng.Source, bits int) *big.Int {
	sieve := smallPrimes()
	words := bits / 64
	buf := make([]big.Word, words)
	mod := new(big.Int)
	for {
		for i := range buf {
			buf[i] = big.Word(src.Uint64())
		}
		buf[words-1] |= 0xC000000000000000
		buf[0] |= 1
		c := new(big.Int).SetBits(append([]big.Word(nil), buf...))
		composite := false
		for _, sp := range sieve {
			if mod.Mod(c, new(big.Int).SetUint64(sp)).Sign() == 0 {
				composite = true
				break
			}
		}
		if !composite && c.ProbablyPrime(20) {
			return c
		}
	}
}

// PublicPEM is the public half of k as GitHub shows an App's key: a PKIX
// "PUBLIC KEY" block.
func PublicPEM(k *rsa.PrivateKey) string {
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		panic(fmt.Sprintf("appkey: marshal a valid key: %v", err)) // can't happen for an RSA key
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

// PrivatePEM is k as GitHub hands an App's private key out: a PKCS #1 "RSA
// PRIVATE KEY" block.
func PrivatePEM(k *rsa.PrivateKey) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
}

// ParsePublic reads a public key PEM, PKIX or PKCS #1.
func ParsePublic(s string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(s))
	if block == nil {
		return nil, fmt.Errorf("%w: no PEM block", ErrKey)
	}
	switch block.Type {
	case "PUBLIC KEY":
		k, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrKey, err)
		}
		rk, ok := k.(*rsa.PublicKey)
		if !ok {
			return nil, fmt.Errorf("%w: a %T", ErrKey, k)
		}
		return rk, nil
	case "RSA PUBLIC KEY":
		k, err := x509.ParsePKCS1PublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrKey, err)
		}
		return k, nil
	}
	return nil, fmt.Errorf("%w: a %q block", ErrKey, block.Type)
}
