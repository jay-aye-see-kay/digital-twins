package gitmodel

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// A pull request's whole diff and patch, as GitHub serves them for the diff
// and patch media types: `git diff` and `git format-patch` with git's
// defaults, written here from the model and checked byte for byte against
// the git binary (text_test.go). What GitHub runs was observed on 2026-12-02
// against 35 of cli/cli's pull requests, read-only (docs/diffs.md):
//
//	diff:  git diff <merge base> <head>
//	patch: git format-patch --always --no-signature --stdout <merge base>..<head>
//
// with git's default inter-hunk context (0, where a changed file's own patch
// has 1), and object IDs abbreviated as git does for the repository: 11 hex
// digits on cli/cli, git's automatic length for a repository of its size.
// The twin's repositories are small, where git's automatic length is its
// minimum, 7 (abbrevLen).

// ErrBinaryPatch means a patch would carry a binary file's change, which
// format-patch writes as a "GIT binary patch": the content deflated by zlib
// and base85-encoded. Those bytes depend on zlib's compressor, which Go's
// doesn't reproduce, so the twin can't write them.
var ErrBinaryPatch = errors.New("a binary file's patch is not modelled")

// abbrevLen is how many hex digits of a blob's ID the index line shows: git's
// minimum automatic length, which it uses until a repository holds about
// 2^15 objects. Git lengthens one that is ambiguous in the repository; the
// twin doesn't (a 7-digit clash needs far more objects than a test holds).
const abbrevLen = 7

// statWidth is format-patch's diffstat width (MAIL_DEFAULT_WRAP).
const statWidth = 72

// mailWidth is the width git folds the From and Subject headers at, and
// rfc2047Width the width of a header line with encoded words (RFC 2047).
const (
	mailWidth    = 78
	rfc2047Width = 76
)

// Diff is `git diff <from> <to>` with no configuration: every changed file
// with git's headers, renames found as git finds them, binary files as
// "Binary files ... differ". An empty from is the empty tree. It is "" for
// an unknown to.
func (s *Store) Diff(from, to string) string {
	t, ok := s.commits[to]
	if !ok {
		return ""
	}
	oldSide, newSide := sideOf(s.commits[from]), sideOf(t)
	var b strings.Builder
	writeDiff(&b, oldSide, newSide, diffTrees(oldSide, newSide, 0))
	return b.String()
}

// FormatPatch is `git format-patch --always --no-signature --stdout` of the
// commits, oldest first: one mail per commit, each against its first parent,
// numbered "[PATCH i/n]" when there are several. Merge commits are left out,
// as format-patch leaves them out; an empty commit is kept (--always), with
// its headers and message only. A commit that changes a binary file's
// content is ErrBinaryPatch.
func (s *Store) FormatPatch(shas []string) (string, error) {
	var commits []*Commit
	for _, sha := range shas {
		if c, ok := s.commits[sha]; ok && len(c.Parents) <= 1 {
			commits = append(commits, c)
		}
	}
	var b strings.Builder
	for i, c := range commits {
		if i > 0 {
			b.WriteByte('\n')
		}
		var parent *Commit
		if len(c.Parents) == 1 {
			parent = s.commits[c.Parents[0]]
		}
		if err := writeMail(&b, c, sideOf(parent), i+1, len(commits)); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func writeMail(b *strings.Builder, c *Commit, parent treeSide, n, total int) error {
	b.WriteString("From " + c.SHA + " Mon Sep 17 00:00:00 2001\n")
	writeFrom(b, c.Author.Identity)
	b.WriteString("Date: " + c.Author.When.Format("Mon, 2 Jan 2006 15:04:05 -0700") + "\n")
	subject, body := splitMessage(c.Message)
	header := "Subject: [PATCH] "
	if total > 1 {
		header = "Subject: [PATCH " + strconv.Itoa(n) + "/" + strconv.Itoa(total) + "] "
	}
	b.WriteString(header)
	if needsRFC2047(subject) {
		writeRFC2047(b, subject, len(header), false)
	} else {
		writeWrapped(b, subject, len(header), mailWidth)
	}
	b.WriteByte('\n')
	if hasNonASCII(c.Message) {
		b.WriteString("MIME-Version: 1.0\nContent-Type: text/plain; charset=UTF-8\nContent-Transfer-Encoding: 8bit\n")
	}
	b.WriteByte('\n')
	b.WriteString(body)
	own := sideOf(c)
	diffs := diffTrees(parent, own, 0)
	for _, f := range diffs {
		if f.Binary && (f.Status != Renamed || parent.files[f.PreviousPath] != c.Files[f.Path]) {
			return fmt.Errorf("%w: %s in %s", ErrBinaryPatch, f.Path, c.SHA)
		}
	}
	if len(diffs) == 0 {
		return nil
	}
	b.WriteString("---\n")
	writeStat(b, parent, own, diffs)
	writeSummary(b, diffs)
	b.WriteByte('\n')
	writeDiff(b, parent, own, diffs)
	return nil
}

// writeFrom is the From header (git's pp_user_info for mail): the name
// encoded if it isn't ASCII, quoted if it has an RFC 822 special, folded at
// 78 columns, and the address moved to the next line if it wouldn't fit.
func writeFrom(b *strings.Builder, who Identity) {
	const prefix = "From: "
	b.WriteString(prefix)
	width := mailWidth
	start := b.Len()
	switch {
	case needsRFC2047(who.Name):
		writeRFC2047(b, who.Name, len(prefix), true)
		width = rfc2047Width
	case needsRFC822Quote(who.Name):
		writeWrapped(b, rfc822Quote(who.Name), len(prefix), mailWidth)
	default:
		writeWrapped(b, who.Name, len(prefix), mailWidth)
	}
	written := b.String()[start:]
	lineLen := len(prefix) + len(written)
	if i := strings.LastIndexByte(written, '\n'); i >= 0 {
		lineLen = len(written) - i - 1
	}
	if width < lineLen+len(" <")+len(who.Email)+len(">") {
		b.WriteByte('\n')
	}
	b.WriteString(" <" + who.Email + ">\n")
}

// splitMessage is a commit message as format-patch mails it: the subject is
// the first paragraph's lines, each trimmed at the end and joined by spaces,
// and the body is the rest from its first non-blank line, each line trimmed
// at the end and ending in a newline, with no blank lines at the end (git's
// format_subject and pp_remainder).
func splitMessage(message string) (subject, body string) {
	lines := strings.Split(message, "\n")
	i := 0
	for i < len(lines) && trimSpace(lines[i]) == "" {
		i++
	}
	var parts []string
	for ; i < len(lines); i++ {
		l := trimSpace(lines[i])
		if l == "" {
			break
		}
		parts = append(parts, l)
	}
	for i < len(lines) && trimSpace(lines[i]) == "" {
		i++
	}
	end := len(lines)
	for end > i && trimSpace(lines[end-1]) == "" {
		end--
	}
	var bb strings.Builder
	for _, l := range lines[i:end] {
		bb.WriteString(trimSpace(l) + "\n")
	}
	return strings.Join(parts, " "), bb.String()
}

// trimSpace trims git's whitespace (space, tab, newline, carriage return)
// from the end of a line.
func trimSpace(s string) string { return strings.TrimRight(s, " \t\n\r") }

func isGitSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func hasNonASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return true
		}
	}
	return false
}

// needsRFC2047 is git's needs_rfc2047_encoding: a byte that isn't ASCII, a
// newline, or "=?".
func needsRFC2047(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 || s[i] == '\n' || (s[i] == '=' && i+1 < len(s) && s[i+1] == '?') {
			return true
		}
	}
	return false
}

// writeRFC2047 writes s as RFC 2047 "Q" encoded words (git's add_rfc2047),
// starting on a line that already has used columns, breaking into a new
// encoded word on the next line before one would pass 76 columns. A
// multi-byte UTF-8 character is never split. address is git's
// RFC2047_ADDRESS, which encodes more.
func writeRFC2047(b *strings.Builder, s string, used int, address bool) {
	const open = "=?UTF-8?q?"
	b.WriteString(open)
	lineLen := used + len(open)
	for i := 0; i < len(s); {
		n := utf8Len(s[i:])
		special := n > 1 || rfc2047Special(s[i], address)
		encLen := 1
		if special {
			encLen = 3 * n
		}
		if lineLen+encLen+2 > rfc2047Width {
			b.WriteString("?=\n " + open)
			lineLen = len(open) + 1
		}
		for j := range n {
			if special {
				b.WriteString("=" + strings.ToUpper(strconv.FormatUint(uint64(s[i+j])|0x100, 16)[1:]))
			} else {
				b.WriteByte(s[i+j])
			}
		}
		lineLen += encLen
		i += n
	}
	b.WriteString("?=")
}

// utf8Len is the length of the UTF-8 character s starts with, or 1 if it
// isn't one (git's mbs_chrlen).
func utf8Len(s string) int {
	c := s[0]
	var n int
	switch {
	case c < 0x80:
		return 1
	case c&0xe0 == 0xc0:
		n = 2
	case c&0xf0 == 0xe0:
		n = 3
	case c&0xf8 == 0xf0:
		n = 4
	default:
		return 1
	}
	if len(s) < n {
		return 1
	}
	for i := 1; i < n; i++ {
		if s[i]&0xc0 != 0x80 {
			return 1
		}
	}
	return n
}

// rfc2047Special is git's is_rfc2047_special.
func rfc2047Special(c byte, address bool) bool {
	if c >= 0x80 || c < 0x20 || c == 0x7f || isGitSpace(c) || c == '=' || c == '?' || c == '_' {
		return true
	}
	if !address {
		return false
	}
	alnum := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	return !alnum && c != '!' && c != '*' && c != '+' && c != '-' && c != '/'
}

// needsRFC822Quote is git's needs_rfc822_quoting: a name with an RFC 822
// special.
func needsRFC822Quote(s string) bool { return strings.ContainsAny(s, "()<>[]:;@,.\"\\") }

func rfc822Quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		if s[i] == '"' || s[i] == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('"')
	return b.String()
}

// writeWrapped is git's strbuf_add_wrapped_text with a first line that
// already has used columns and a continuation indent of one space: words go
// on a line while it stays within width columns, a tab moves to the next
// multiple of 8, and display escapes (ESC [ ... m) take no room. The text is
// ASCII (anything else is encoded first), so a byte is a column.
func writeWrapped(b *strings.Builder, text string, used, width int) {
	const indent2 = 1
	bol, w, indent := 0, used, 0
	space := 0 // the start of the pending text; -1 for none
	for i := 0; ; {
		for skip := escapeLen(text[i:]); skip > 0; skip = escapeLen(text[i:]) {
			i += skip
		}
		if i < len(text) && !isGitSpace(text[i]) {
			w++
			i++
			continue
		}
		if w > width && space >= 0 {
			// Past the width: break before the last word, which the next
			// line starts with.
			b.WriteByte('\n')
			if isGitSpace(text[space]) {
				space++
			}
			i, bol, space = space, space, -1
			w, indent = indent2, indent2
			continue
		}
		start := bol
		if i == len(text) && i == start {
			return
		}
		if space >= 0 {
			start = space
		} else {
			b.WriteString(strings.Repeat(" ", indent))
		}
		b.WriteString(text[start:i])
		if i == len(text) {
			return
		}
		space = i
		switch text[i] {
		case '\t':
			w |= 0x07
		case '\n':
			// A subject or name never holds one: needsRFC2047 sends it to
			// the encoder.
			b.WriteByte(' ')
		}
		w++
		i++
	}
}

// escapeLen is git's display_mode_esc_sequence_len.
func escapeLen(s string) int {
	if len(s) < 2 || s[0] != '\033' || s[1] != '[' {
		return 0
	}
	i := 2
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == ';') {
		i++
	}
	if i < len(s) && s[i] == 'm' {
		return i + 1
	}
	return 0
}

// writeDiff writes each file's diff as `git diff` prints it. A change of
// type is the old file deleted and the new one added, at one path.
func writeDiff(b *strings.Builder, oldSide, newSide treeSide, diffs []FileDiff) {
	for _, f := range diffs {
		if f.Status == Modified && fileType(f.OldMode) != fileType(f.NewMode) {
			gone := diffFile(f.Path, Removed, oldSide.text(f.Path), "", 0)
			gone.OldMode = f.OldMode
			writeFileDiff(b, oldSide, newSide, gone)
			made := diffFile(f.Path, Added, "", newSide.text(f.Path), 0)
			made.NewMode = f.NewMode
			writeFileDiff(b, oldSide, newSide, made)
			continue
		}
		writeFileDiff(b, oldSide, newSide, f)
	}
}

// objectID is the abbreviated ID a diff's index line shows for a path: its
// blob's, or a submodule's commit.
func objectID(s treeSide, p string) string {
	if s.modes[p] == ModeGitlink {
		return s.files[p][:abbrevLen]
	}
	return BlobSHA(s.files[p])[:abbrevLen]
}

func writeFileDiff(b *strings.Builder, oldSide, newSide treeSide, f FileDiff) {
	oldPath := f.Path
	if f.Status == Renamed {
		oldPath = f.PreviousPath
	}
	a, bName := quoteTwo("a/", oldPath), quoteTwo("b/", f.Path)
	b.WriteString("diff --git " + a + " " + bName + "\n")
	if (f.Status == Modified || f.Status == Renamed) && f.OldMode != f.NewMode {
		b.WriteString("old mode " + string(f.OldMode) + "\nnew mode " + string(f.NewMode) + "\n")
	}
	oldBlob, newBlob := strings.Repeat("0", abbrevLen), strings.Repeat("0", abbrevLen)
	switch f.Status {
	case Added:
		b.WriteString("new file mode " + string(f.NewMode) + "\n")
		newBlob = objectID(newSide, f.Path)
	case Removed:
		b.WriteString("deleted file mode " + string(f.OldMode) + "\n")
		oldBlob = objectID(oldSide, oldPath)
	case Renamed:
		b.WriteString("similarity index " + strconv.Itoa(f.Similarity) + "%\n")
		b.WriteString("rename from " + cQuote(oldPath) + "\nrename to " + cQuote(f.Path) + "\n")
		fallthrough
	case Modified:
		oldBlob, newBlob = objectID(oldSide, oldPath), objectID(newSide, f.Path)
	}
	if (f.Status == Renamed || f.Status == Modified) && oldBlob == newBlob {
		return // moved, or only its mode changed: headers only
	}
	b.WriteString("index " + oldBlob + ".." + newBlob)
	if (f.Status == Modified || f.Status == Renamed) && f.OldMode == f.NewMode {
		b.WriteString(" " + string(f.NewMode))
	}
	b.WriteByte('\n')
	oldLabel, newLabel := a, bName
	if f.Status == Added {
		oldLabel = "/dev/null"
	}
	if f.Status == Removed {
		newLabel = "/dev/null"
	}
	if f.Binary {
		b.WriteString("Binary files " + oldLabel + " and " + newLabel + " differ\n")
		return
	}
	if len(f.Hunks) == 0 {
		return // an empty file added or removed: headers only
	}
	b.WriteString("--- " + oldLabel + labelTab(oldLabel) + "\n")
	b.WriteString("+++ " + newLabel + labelTab(newLabel) + "\n")
	b.WriteString(f.Patch() + "\n")
}

// labelTab is the tab git puts after a ---/+++ label that has a space, so
// the name's end is unambiguous.
func labelTab(label string) string {
	if strings.Contains(label, " ") {
		return "\t"
	}
	return ""
}

// cQuote is git's quote_c_style with core.quotePath on: a path with a
// control character, a quote, a backslash or a byte that isn't ASCII is
// double-quoted, with C escapes and octal for the rest.
func cQuote(s string) string {
	q, ok := cQuoteBody(s)
	if !ok {
		return s
	}
	return `"` + q + `"`
}

// quoteTwo is git's quote_two: prefix and path quoted together if the path
// needs it.
func quoteTwo(prefix, path string) string {
	q, ok := cQuoteBody(path)
	if !ok {
		return prefix + path
	}
	return `"` + prefix + q + `"`
}

// cQuoteBody is s with git's C escapes and whether it needed any.
func cQuoteBody(s string) (string, bool) {
	needs := false
	for i := range len(s) {
		if c := s[i]; c < 0x20 || c == '"' || c == '\\' || c >= 0x7f {
			needs = true
			break
		}
	}
	if !needs {
		return s, false
	}
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		switch c {
		case '\a':
			b.WriteString(`\a`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\v':
			b.WriteString(`\v`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			if c < 0x20 || c >= 0x7f {
				b.WriteByte('\\')
				b.WriteByte('0' + c>>6&3)
				b.WriteByte('0' + c>>3&7)
				b.WriteByte('0' + c&7)
			} else {
				b.WriteByte(c)
			}
		}
	}
	return b.String(), true
}

// statName is a file's name in the diffstat (git's fill_print_name): a
// rename as pprint_rename writes it.
func statName(f FileDiff) string {
	if f.Status == Renamed {
		return renameName(f.PreviousPath, f.Path)
	}
	return cQuote(f.Path)
}

// renameName is git's pprint_rename: "a => b", with a common leading
// directory and trailing part outside braces, "dir/{a => b}/rest".
func renameName(a, b string) string {
	if _, qa := cQuoteBody(a); qa {
		return cQuote(a) + " => " + cQuote(b)
	}
	if _, qb := cQuoteBody(b); qb {
		return cQuote(a) + " => " + cQuote(b)
	}
	pfx := 0
	for i := 0; i < len(a) && i < len(b) && a[i] == b[i]; i++ {
		if a[i] == '/' {
			pfx = i + 1
		}
	}
	sfx := 0
	adjust := 0
	if pfx > 0 {
		adjust = 1
	}
	// Walk back from each string's end (its NUL, in git) while they agree,
	// running one into the prefix to see its slash.
	for i, j := len(a), len(b); i >= pfx-adjust && j >= pfx-adjust; i, j = i-1, j-1 {
		ca, cb := byte(0), byte(0)
		if i < len(a) {
			ca = a[i]
		}
		if j < len(b) {
			cb = b[j]
		}
		if ca != cb {
			break
		}
		if ca == '/' {
			sfx = len(a) - i
		}
	}
	aMid, bMid := max(len(a)-pfx-sfx, 0), max(len(b)-pfx-sfx, 0)
	var out strings.Builder
	if pfx+sfx > 0 {
		out.WriteString(a[:pfx] + "{")
	}
	out.WriteString(a[pfx:pfx+aMid] + " => " + b[pfx:pfx+bMid])
	if pfx+sfx > 0 {
		out.WriteString("}" + a[len(a)-sfx:])
	}
	return out.String()
}

// statRow is one file of the diffstat: a binary file's added and deleted
// are its sizes in bytes, after and before (0 and 0 when it only moved).
type statRow struct {
	name           string
	added, deleted int
	binary         bool
}

// writeStat is format-patch's diffstat (git's show_stats at 72 columns):
// each file's name, cut from the left with "..." to fit, its changes and a
// graph scaled to the widest, a binary file's sizes, then the totals.
func writeStat(b *strings.Builder, oldSide, newSide treeSide, diffs []FileDiff) {
	oldFiles, newFiles := oldSide.files, newSide.files
	rows := make([]statRow, len(diffs))
	for i, f := range diffs {
		oldPath := f.Path
		if f.Status == Renamed {
			oldPath = f.PreviousPath
		}
		r := statRow{name: statName(f), added: f.Additions, deleted: f.Deletions, binary: f.Binary}
		if f.Binary && oldFiles[oldPath] != newFiles[f.Path] {
			r.added, r.deleted = len(newFiles[f.Path]), len(oldFiles[oldPath])
		}
		rows[i] = r
	}
	l := newStatLayout(rows)
	adds, dels := 0, 0
	for _, r := range rows {
		l.write(b, r)
		if !r.binary {
			adds += r.added
			dels += r.deleted
		}
	}
	b.WriteString(statTotals(len(rows), adds, dels))
}

// statLayout is the diffstat's columns: the name's width, the count's and
// the graph's, and the largest change the graph is scaled to.
type statLayout struct {
	nameWidth, numberWidth, graphWidth, maxChange int
}

// newStatLayout fits the columns into the width as git does.
func newStatLayout(rows []statRow) statLayout {
	maxLen, maxChange, numberWidth, binWidth := 0, 0, 0, 0
	for _, r := range rows {
		maxLen = max(maxLen, len(r.name))
		if r.binary {
			// "Bin XXX -> YYY bytes", with the counts aligned with "Bin".
			binWidth = max(binWidth, 14+decimalWidth(r.added)+decimalWidth(r.deleted))
			numberWidth = 3
			continue
		}
		maxChange = max(maxChange, r.added+r.deleted)
	}
	numberWidth = max(numberWidth, decimalWidth(maxChange))
	width := max(statWidth, 16+6+numberWidth)
	graphWidth := maxChange
	if maxChange+4 <= binWidth {
		graphWidth = binWidth - 4
	}
	nameWidth := maxLen
	if nameWidth+numberWidth+6+graphWidth > width {
		if graphWidth > width*3/8-numberWidth-6 {
			graphWidth = max(width*3/8-numberWidth-6, 6)
		}
		if nameWidth > width-numberWidth-6-graphWidth {
			nameWidth = width - numberWidth - 6 - graphWidth
		} else {
			graphWidth = width - numberWidth - 6 - nameWidth
		}
	}
	return statLayout{nameWidth: nameWidth, numberWidth: numberWidth, graphWidth: graphWidth, maxChange: maxChange}
}

// write writes one file's line.
func (l statLayout) write(b *strings.Builder, r statRow) {
	name, prefix := r.name, ""
	n := l.nameWidth
	if l.nameWidth < len(name) {
		prefix = "..."
		n -= 3
		name = name[len(name)-n:]
		if slash := strings.IndexByte(name, '/'); slash >= 0 {
			name = name[slash:]
		}
	}
	pad := strings.Repeat(" ", max(n-len(name), 0))
	if r.binary {
		b.WriteString(" " + prefix + name + pad + " | " + leftPad("Bin", l.numberWidth))
		if r.added == 0 && r.deleted == 0 {
			b.WriteByte('\n')
			return
		}
		b.WriteString(" " + strconv.Itoa(r.deleted) + " -> " + strconv.Itoa(r.added) + " bytes\n")
		return
	}
	add, del := l.graph(r.added, r.deleted)
	b.WriteString(" " + prefix + name + pad + " | " + leftPad(strconv.Itoa(r.added+r.deleted), l.numberWidth))
	if r.added+r.deleted > 0 {
		b.WriteByte(' ')
	}
	b.WriteString(strings.Repeat("+", add) + strings.Repeat("-", del) + "\n")
}

// graph is how many + and - a file's line shows: its counts, scaled down
// when the widest change doesn't fit, keeping one of each.
func (l statLayout) graph(add, del int) (plus, minus int) {
	if l.graphWidth > l.maxChange {
		return add, del
	}
	total := scaleLinear(add+del, l.graphWidth, l.maxChange)
	if total < 2 && add > 0 && del > 0 {
		total = 2
	}
	if add < del {
		plus = scaleLinear(add, l.graphWidth, l.maxChange)
		return plus, total - plus
	}
	minus = scaleLinear(del, l.graphWidth, l.maxChange)
	return total - minus, minus
}

// statTotals is git's print_stat_summary_inserts_deletes.
func statTotals(files, adds, dels int) string {
	s := " " + strconv.Itoa(files) + " files changed"
	if files == 1 {
		s = " 1 file changed"
	}
	plural := func(n int, one, many string) string {
		if n == 1 {
			return ", 1 " + one
		}
		return ", " + strconv.Itoa(n) + " " + many
	}
	if adds > 0 || dels == 0 {
		s += plural(adds, "insertion(+)", "insertions(+)")
	}
	if dels > 0 || adds == 0 {
		s += plural(dels, "deletion(-)", "deletions(-)")
	}
	return s + "\n"
}

// writeSummary is format-patch's --summary: files created, deleted and
// renamed.
func writeSummary(b *strings.Builder, diffs []FileDiff) {
	for _, f := range diffs {
		switch f.Status {
		case Added:
			b.WriteString(" create mode " + string(f.NewMode) + " " + cQuote(f.Path) + "\n")
		case Removed:
			b.WriteString(" delete mode " + string(f.OldMode) + " " + cQuote(f.Path) + "\n")
		case Renamed:
			b.WriteString(" rename " + renameName(f.PreviousPath, f.Path) + " (" + strconv.Itoa(f.Similarity) + "%)\n")
			if f.OldMode != f.NewMode {
				b.WriteString(" mode change " + string(f.OldMode) + " => " + string(f.NewMode) + "\n") // git names no path after a rename's
			}
		case Modified:
			if f.OldMode != f.NewMode {
				b.WriteString(" mode change " + string(f.OldMode) + " => " + string(f.NewMode) + " " + cQuote(f.Path) + "\n")
			}
		}
	}
}

// scaleLinear is git's: at least one column for any change.
func scaleLinear(it, width, maxChange int) int {
	if it == 0 {
		return 0
	}
	return 1 + it*(width-1)/maxChange
}

func decimalWidth(n int) int { return len(strconv.Itoa(n)) }

func leftPad(s string, width int) string {
	return strings.Repeat(" ", max(width-len(s), 0)) + s
}
