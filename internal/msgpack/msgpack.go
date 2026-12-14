// Package msgpack is the small slice of MessagePack the twin needs: unsigned
// integers, strings and the array headers in front of them. GitHub builds
// node IDs and pagination cursors from MessagePack arrays, so the twin does
// too (internal/ids, internal/projection).
package msgpack

import (
	"errors"
	"fmt"
	"math"
)

// ErrMalformed means the bytes aren't a MessagePack value this package reads.
var ErrMalformed = errors.New("malformed MessagePack")

// Array headers for the one- to four-element arrays IDs and cursors use.
const (
	// Array1 introduces an array of one element.
	Array1 byte = 0x91
	// Array2 introduces an array of two elements.
	Array2 byte = 0x92
	// Array3 introduces an array of three elements.
	Array3 byte = 0x93
	// Array4 introduces an array of four elements.
	Array4 byte = 0x94
)

// AppendUint appends n as the shortest MessagePack unsigned integer.
func AppendUint(buf []byte, n uint64) []byte {
	switch {
	case n < 1<<7:
		return append(buf, byte(n&0x7f))
	case n <= math.MaxUint8:
		return append(buf, 0xcc, byte(n&0xff))
	case n <= math.MaxUint16:
		return append(buf, 0xcd, byte(n>>8&0xff), byte(n&0xff))
	case n <= math.MaxUint32:
		return append(buf, 0xce, byte(n>>24&0xff), byte(n>>16&0xff), byte(n>>8&0xff), byte(n&0xff))
	default:
		buf = append(buf, 0xcf)
		for shift := 56; shift >= 0; shift -= 8 {
			buf = append(buf, byte(n>>shift&0xff))
		}
		return buf
	}
}

// ReadUint reads an unsigned integer from the front of b and returns the rest.
func ReadUint(b []byte) (uint64, []byte, error) {
	if len(b) == 0 {
		return 0, nil, fmt.Errorf("%w: no integer", ErrMalformed)
	}
	if b[0] < 1<<7 {
		return uint64(b[0]), b[1:], nil
	}
	width, ok := map[byte]int{0xcc: 1, 0xcd: 2, 0xce: 4, 0xcf: 8}[b[0]]
	if !ok || len(b) < 1+width {
		return 0, nil, fmt.Errorf("%w: not an unsigned integer", ErrMalformed)
	}
	var n uint64
	for _, c := range b[1 : 1+width] {
		n = n<<8 | uint64(c)
	}
	return n, b[1+width:], nil
}

// AppendString appends s as GitHub's encoder writes a string: a fixstr
// under 32 bytes, else a str 16, never a str 8 (as encoders that predate
// str 8 write it; captured: a SHA in a commit's, blob's and tag's node ID
// is da 00 28, cli/cli#9595's merge commit and git-rest 016 and 224).
// Strings of 64 KiB or more are refused: nothing the twin encodes is that
// long.
func AppendString(buf []byte, s string) ([]byte, error) {
	switch n := len(s); {
	case n < 32:
		buf = append(buf, 0xa0|byte(n))
	case n <= math.MaxUint16:
		buf = append(buf, 0xda, byte(n>>8), byte(n&0xff))
	default:
		return nil, fmt.Errorf("%w: a string of %d bytes is too long", ErrMalformed, n)
	}
	return append(buf, s...), nil
}

// ReadString reads a string from the front of b and returns the rest.
func ReadString(b []byte) (string, []byte, error) {
	if len(b) == 0 {
		return "", nil, fmt.Errorf("%w: no string", ErrMalformed)
	}
	var n, header int
	switch {
	case b[0]&0xe0 == 0xa0:
		n, header = int(b[0]&0x1f), 1
	case b[0] == 0xd9 && len(b) >= 2:
		n, header = int(b[1]), 2
	case b[0] == 0xda && len(b) >= 3:
		n, header = int(b[1])<<8|int(b[2]), 3
	default:
		return "", nil, fmt.Errorf("%w: not a string", ErrMalformed)
	}
	if len(b) < header+n {
		return "", nil, fmt.Errorf("%w: string is cut short", ErrMalformed)
	}
	return string(b[header : header+n]), b[header+n:], nil
}
