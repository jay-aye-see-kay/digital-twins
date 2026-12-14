package gitserve

import "testing"

func TestNewEnough(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]bool{
		"git version 2.56.1\n":               true,
		"git version 2.31.0":                 true,
		"git version 2.30.9":                 false,
		"git version 3.0.0":                  true,
		"git version 2.39.5 (Apple Git-154)": true,
		"git version 1.9.5.msysgit.0":        false,
		"":                                   false,
		"git version unknown":                false,
	} {
		if got := newEnough(v); got != want {
			t.Errorf("newEnough(%q) = %v, want %v", v, got, want)
		}
	}
}
