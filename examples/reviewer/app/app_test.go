package app

import (
	"slices"
	"testing"
)

// TestSigned is the example GitHub gives to test one's own code with:
// https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries#testing-the-webhook-payload-validation
func TestSigned(t *testing.T) {
	t.Parallel()
	const (
		secret    = "It's a Secret to Everybody"
		signature = "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17"
	)
	if !signed(secret, []byte("Hello, World!"), signature) {
		t.Error("GitHub's own signature is refused")
	}
	for name, other := range map[string][3]string{
		"another body":   {secret, "Hello, World?", signature},
		"another secret": {"guess", "Hello, World!", signature},
		"no signature":   {secret, "Hello, World!", ""},
	} {
		if signed(other[0], []byte(other[1]), other[2]) {
			t.Errorf("%s passes", name)
		}
	}
}

func TestFindings(t *testing.T) {
	t.Parallel()
	const diff = `diff --git a/a.go b/a.go
index 1..2 100644
--- a/a.go
+++ b/a.go
@@ -1,3 +1,4 @@ package a
 // TODO: there before
-// TODO: gone
+// A line
++++ b/not-a-file.go TODO: one
 last
@@ -10 +11,2 @@
-ten
\ No newline at end of file
+ten // TODO: two
+eleven
\ No newline at end of file
diff --git "a/caf\303\251.txt" "b/caf\303\251.txt"
new file mode 100644
--- /dev/null
+++ "b/caf\303\251.txt"
@@ -0,0 +1 @@
+TODO: three
diff --git a/old.go b/old.go
deleted file mode 100644
--- a/old.go
+++ /dev/null
@@ -1 +0,0 @@
-TODO: gone too
`
	want := []finding{
		{"a.go", 3, "+++ b/not-a-file.go TODO: one"},
		{"a.go", 11, "ten // TODO: two"},
		{"café.txt", 1, "TODO: three"},
	}
	if got := findings(diff); !slices.Equal(got, want) {
		t.Errorf("found %+v, want %+v", got, want)
	}
}
