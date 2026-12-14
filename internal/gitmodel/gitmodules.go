package gitmodel

import "strings"

// Submodule is one [submodule "name"] section of a .gitmodules file.
type Submodule struct {
	Name, Path, URL string
	// Branch is the branch it tracks, empty for none.
	Branch string
}

// ParseGitmodules reads a .gitmodules file as git reads a config file (card
// 113): sections are [submodule "name"], keys are case-insensitive, values
// are trimmed, can be quoted, and end at an unquoted # or ;. A section with
// no path or no url is left out, as git's submodule config skips it; a name
// given twice keeps the later values, in the place of the first. Sections
// come in the file's order (believed for GitHub's list).
func ParseGitmodules(content string) []Submodule {
	at := map[string]int{}
	cur := -1
	var all []Submodule
	for line := range strings.SplitSeq(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			cur = -1
			name, ok := sectionName(line)
			if !ok {
				continue
			}
			i, seen := at[name]
			if !seen {
				i = len(all)
				at[name] = i
				all = append(all, Submodule{Name: name})
			}
			cur = i
			continue
		}
		if cur < 0 {
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "path":
			all[cur].Path = configValue(value)
		case "url":
			all[cur].URL = configValue(value)
		case "branch":
			all[cur].Branch = configValue(value)
		}
	}
	var out []Submodule
	for _, s := range all {
		if s.Path != "" && s.URL != "" {
			out = append(out, s)
		}
	}
	return out
}

// sectionName is the name of a [submodule "name"] header.
func sectionName(line string) (string, bool) {
	inner, ok := strings.CutPrefix(line, "[")
	if !ok {
		return "", false
	}
	before, _, ok := strings.CutLast(inner, "]")
	if !ok {
		return "", false
	}
	kind, quoted, _ := strings.Cut(strings.TrimSpace(before), " ")
	if !strings.EqualFold(kind, "submodule") {
		return "", false
	}
	quoted = strings.TrimSpace(quoted)
	if len(quoted) < 2 || quoted[0] != '"' || quoted[len(quoted)-1] != '"' {
		return "", false
	}
	name := strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(quoted[1 : len(quoted)-1])
	return name, name != ""
}

// configValue is a config value as git reads it: quotes removed, the
// escapes \", \\, \n and \t, and a comment from an unquoted # or ;.
func configValue(raw string) string {
	var b strings.Builder
	quoted := false
	raw = strings.TrimSpace(raw)
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case c == '"':
			quoted = !quoted
		case c == '\\' && i+1 < len(raw):
			i++
			b.WriteByte(unescape(raw[i]))
		case (c == '#' || c == ';') && !quoted:
			return strings.TrimSpace(b.String())
		default:
			b.WriteByte(c)
		}
	}
	return strings.TrimSpace(b.String())
}

// unescape is the character a backslash escape in a config value stands for.
func unescape(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 't':
		return '\t'
	}
	return c
}
