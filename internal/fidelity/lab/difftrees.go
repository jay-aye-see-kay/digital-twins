package lab

import (
	"fmt"
	"strings"
)

// The diffs capture (scripts/capture/diffs.sh) pushes these two trees to
// sandbox-a, as a base branch and a head branch one commit each, and reads the
// pull request between them. The capture script gets them from
// `go run ./cmd/fidelity trees DIR`, and the diffs chapter pushes the same
// bytes, so GitHub and the twin diff identical commits (docs/diffs.md).
//
// Each file probes one rule: headings and hunk joins, renames either side of
// git's 50% and with or without the same basename, binary files, CRLF, a
// last line without a newline, control characters and the escapes GitHub
// shows in caret notation, an empty file, a long file, and added files whose
// patches straddle the size GitHub stops showing a patch at.

// diffsDir holds every file the capture writes.
const diffsDir = "diffs/"

// DiffBase is the base branch's commit: the files the head changes.
func DiffBase() map[string]string {
	return map[string]string{
		diffsDir + "code.go":    diffCode(nil),
		diffsDir + "same.txt":   numbered("same", 20),
		diffsDir + "edit.md":    numbered("edit", 30),
		diffsDir + "sim60.txt":  numbered("similar sixty", 10),
		diffsDir + "sim40.txt":  numbered("similar forty", 10),
		diffsDir + "logo.png":   "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01base",
		diffsDir + "crlf.txt":   strings.ReplaceAll(numbered("crlf", 8), "\n", "\r\n"),
		diffsDir + "nonl.txt":   strings.TrimSuffix(numbered("nonl", 6), "\n"),
		diffsDir + "ctrl.txt":   diffCtrl("base"),
		diffsDir + "gone.txt":   numbered("gone", 4),
		diffsDir + "keep.txt":   numbered("keep", 4),
		diffsDir + "a/dup.txt":  numbered("dup", 12),
		diffsDir + "b/dup.txt":  numbered("dup", 12),
		diffsDir + "longer.txt": numbered("longer", 40),
	}
}

// DiffHead is the head branch's commit.
func DiffHead() map[string]string {
	edit := strings.Replace(numbered("edit", 30), "edit 10 ", "EDIT 10 ", 1)
	edit = strings.Replace(edit, "edit 20 ", "EDIT 20 ", 1)
	sim60, sim40 := numbered("similar sixty", 10), numbered("similar forty", 10)
	for i := 1; i <= 4; i++ {
		sim60 = strings.Replace(sim60, fmt.Sprintf("similar sixty %02d ", i), fmt.Sprintf("changed sixty %02d ", i), 1)
	}
	for i := 1; i <= 6; i++ {
		sim40 = strings.Replace(sim40, fmt.Sprintf("similar forty %02d ", i), fmt.Sprintf("changed forty %02d ", i), 1)
	}
	head := map[string]string{
		diffsDir + "code.go":        diffCode(map[int]string{14: "\treturn 140", 21: "\treturn 210", 40: "\treturn 400", 49: "\treturn 490"}),
		diffsDir + "moved/same.txt": numbered("same", 20),
		diffsDir + "docs/edited.md": edit,
		diffsDir + "w/sim60b.txt":   sim60,
		diffsDir + "w/sim40b.txt":   sim40,
		diffsDir + "logo.png":       "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01head",
		diffsDir + "new.bin":        "\x00\x01\x02binary",
		diffsDir + "crlf.txt":       strings.ReplaceAll(strings.Replace(numbered("crlf", 8), "crlf 04 ", "CRLF 04 ", 1), "\n", "\r\n"),
		diffsDir + "nonl.txt":       strings.TrimSuffix(strings.Replace(numbered("nonl", 6), "nonl 06 ", "NONL 06 ", 1), "\n"),
		diffsDir + "ctrl.txt":       diffCtrl("head"),
		diffsDir + "keep.txt":       numbered("keep", 4),
		diffsDir + "c/dup.txt":      numbered("dup", 12),
		diffsDir + "empty":          "",
		diffsDir + "longer.txt":     numbered("longer", 40) + shortLines(12000),
	}
	for _, size := range DiffPatchSizes() {
		head[fmt.Sprintf("%sbig/%06d.txt", diffsDir, size)] = addedWithPatch(size)
	}
	return head
}

// DiffPatchSizes are the patch lengths, in bytes, of the added files in
// diffs/big/: around 100 KiB, where cli/cli's pull requests showed patches of
// up to 101,994 bytes and none from 105,175.
func DiffPatchSizes() []int {
	return []int{101_995, 102_200, 102_350, 102_399, 102_400, 102_401, 102_450, 102_600, 103_000, 104_000, 105_100}
}

// numbered is n lines "<word> NN ..." padded to about 40 bytes each.
func numbered(word string, n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%s %02d %s\n", word, i, strings.Repeat(".", max(1, 36-len(word))))
	}
	return b.String()
}

// shortLines is n six-byte lines: many lines in a patch under 100 KiB, to
// tell a line cap from a byte cap.
func shortLines(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "%05d\n", i)
	}
	return b.String()
}

// diffCode is a Go file of six-line functions, with some lines replaced.
// Changes 7 lines apart join in one hunk on GitHub, 8 apart don't; each
// hunk's heading is the func above it.
func diffCode(changed map[int]string) string {
	lines := make([]string, 0, 2+10*7)
	lines = append(lines, "package diffs", "")
	for f := range 10 {
		lines = append(lines, fmt.Sprintf("func f%d() int {", f))
		for j := range 4 {
			lines = append(lines, fmt.Sprintf("\t_ = %d", f*10+j))
		}
		lines = append(lines, fmt.Sprintf("\treturn %d", f), "}", "")
	}
	for n, text := range changed {
		lines[n-1] = text
	}
	return strings.Join(lines, "\n") + "\n"
}

// diffCtrl has the escapes GitHub shows in caret notation (\u0000, \u0008,
// \u001b, \u001f) and one it was seen to leave (\u000b) as text, and real
// ESC and SOH bytes, which aren't binary to git.
func diffCtrl(version string) string {
	return "escapes \\u0000 \\u0008 \\u001b \\u001f \\u000b\n" +
		"bytes \x1b[1m and \x01\n" +
		"version " + version + "\n" +
		"after \\u0000\n"
}

// addedWithPatch is a new file whose patch (`@@ -0,0 +1,N @@` and a "+" line
// each) is size bytes: lines of 100 bytes and a last line of 1 to 200 bytes
// that makes up the rest, which some N always allows.
func addedWithPatch(size int) string {
	const lineBytes = 100 // with its newline
	for n := max(1, size/(lineBytes+1)-3); ; n++ {
		header := len(fmt.Sprintf("@@ -0,0 +1,%d @@", n))
		// Each line adds "\n+" and its text: its length plus one.
		last := size - header - (n-1)*(lineBytes+1) - 2 // "\n+", then the text
		if last < 1 || last > 2*lineBytes {
			continue
		}
		var b strings.Builder
		for i := range n - 1 {
			line := fmt.Sprintf("line %06d ", i+1)
			b.WriteString(line + strings.Repeat("x", lineBytes-1-len(line)) + "\n")
		}
		b.WriteString(strings.Repeat("y", last) + "\n")
		return b.String()
	}
}

// DiffLineCounts are the added files of the diff-lines capture, by line
// count: where GitHub's line cap is.
func DiffLineCounts() []int {
	return []int{1500, 2000, 2500, 2999, 3000, 3001, 3500, 4000, 5000, 6000, 8000, 10000}
}

// DiffRewriteCounts are the diff-lines capture's files rewritten line for
// line (2N changes): which count the cap is on.
func DiffRewriteCounts() []int { return []int{1000, 1499, 1500, 1501, 2000} }

// diffLinesDir holds every file the diff-lines capture writes.
const diffLinesDir = "diff-lines/"

// DiffLinesBase is the diff-lines capture's base: the files it rewrites.
func DiffLinesBase() map[string]string {
	base := map[string]string{}
	for _, n := range DiffRewriteCounts() {
		base[fmt.Sprintf("%srewrite/%05d.txt", diffLinesDir, n)] = shortLines(n)
	}
	return base
}

// DiffLinesHead is the diff-lines capture's head.
func DiffLinesHead() map[string]string {
	head := map[string]string{}
	for _, n := range DiffLineCounts() {
		head[fmt.Sprintf("%sadd/%05d.txt", diffLinesDir, n)] = shortLines(n)
	}
	for _, n := range DiffRewriteCounts() {
		head[fmt.Sprintf("%srewrite/%05d.txt", diffLinesDir, n)] = strings.ReplaceAll(shortLines(n), "\n", "x\n")
	}
	return head
}

// DiffTreeSets are the capture trees by scenario, for `fidelity trees`.
func DiffTreeSets() map[string][2]map[string]string {
	return map[string][2]map[string]string{
		diffsChapter: {DiffBase(), DiffHead()},
		"diff-lines": {DiffLinesBase(), DiffLinesHead()},
	}
}
