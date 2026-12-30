package pipedomain

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

const (
	fieldName = "name"
	fieldSlug = "slug"
	maxSlug   = 100
)

// slugPattern is a pipeline's, derived or custom, as the page writes it.
var slugPattern = regexp.MustCompile(`^[a-zA-Z0-9]+[a-zA-Z0-9-]*$`)

// reservedSlugs are those that no pipeline can have.
func reservedSlugs() []string { return []string{"suites", "test-engine", "test-suites", "tests"} }

// Taken says whether another of an organisation's pipelines, an archived one too, has a name
// or a slug. The zero value is that none has.
type Taken struct{ name, slug func(string) bool }

// takenIn is what an organisation's pipelines have, but for the one with a slug.
func takenIn(db projection.DB, organization, but string) Taken {
	by := func(column string) func(string) bool {
		return func(value string) bool {
			return db.Has(`SELECT 1 FROM pipelines WHERE organization_id = `+organizationID+` AND `+column+` = ? AND slug <> ?`, organization, value, but)
		}
	}
	return Taken{by(`name`), by(`slug`)}
}

// checkSlug refuses a slug that can't be. field is what the error is about: "the error
// appears on the pipeline's name, when the derived slug" is one of these.
func checkSlug(field, slug string) []refusal.Reason {
	of := ""
	if field == fieldName {
		of = "gives a slug that "
	}
	switch {
	case slug == "":
		return []refusal.Reason{{Field: field, Words: of + WordsBlank}}
	case !slugPattern.MatchString(slug):
		return []refusal.Reason{{Field: field, Words: of + "can only contain alphanumeric characters or dashes and cannot begin with a dash"}}
	case len(slug) > maxSlug:
		return []refusal.Reason{{Field: field, Words: of + fmt.Sprintf("is too long (maximum is %d characters)", maxSlug)}}
	case slices.Contains(reservedSlugs(), slug):
		return []refusal.Reason{{Field: field, Words: of + "is reserved"}}
	}
	return nil
}

// resolveSlug is the slug of a pipeline: the one it is given, which has to be free,
// or the one of its name, with the first of -1, -2 and so on that makes it free.
func resolveSlug(given *string, name string, taken Taken) (string, []refusal.Reason) {
	if given != nil {
		refusals := checkSlug(fieldSlug, *given)
		if taken.slug != nil && taken.slug(*given) {
			refusals = append(refusals, refusal.Reason{Field: fieldSlug, Words: WordsTaken})
		}
		return *given, refusals
	}
	slug, unclear := deriveSlug(name)
	if unclear != "" {
		return "", []refusal.Reason{refusal.Own(fieldName, "the page doesn't settle what slug its "+unclear+" gives: give a slug")}
	}
	free := slug
	for n := 1; taken.slug != nil && taken.slug(free); n++ {
		free = slug + "-" + strconv.Itoa(n)
	}
	return free, checkSlug(fieldName, free)
}

var (
	amount       = regexp.MustCompile(`^\$(\d*)(?:\.(\d+))?$`)
	periods      = regexp.MustCompile(`\.{3,}`)
	abbreviation = regexp.MustCompile(`(^|[^\pL\pN.])((?:\pL\.)+\pL?)([^\pL\pN.]|$)`)
	commaAmount  = regexp.MustCompile(`(^|\s)\$\d[\d.]*,\d`)
)

// deriveSlug is the slug of a name, by the steps of the page ("Deriving a pipeline
// slug from the pipeline's name"), which are followed in its order. unclear is not
// empty for a name that they don't settle, and says what in it.
func deriveSlug(name string) (slug, unclear string) {
	if commaAmount.MatchString(name) {
		return "", "amount with a comma"
	}
	s := strings.ReplaceAll(name, "/", "-")
	s, unclear = periodsToWords(dollarsToWords(s))
	if unclear != "" {
		return "", unclear
	}
	for _, word := range [][2]string{
		{"&", "and"}, {"@", "at"}, {"#", "number"}, {"%", "percent"}, {"+", "plus"}, {"*", "star"}, {"=", "equals"}, {`\`, "slash"},
	} {
		s = strings.ReplaceAll(s, word[0], " "+word[1]+" ")
	}
	var b strings.Builder
	was := []rune(s)
	for i, r := range was {
		switch {
		case r == '\'' && i > 0 && unicode.IsLetter(was[i-1]):
		case r == ',' && i > 0 && i+1 < len(was) && digit(was[i-1]) && digit(was[i+1]):
		default:
			ascii, ok := toASCII(r)
			if !ok {
				return "", fmt.Sprintf("%q", r)
			}
			b.WriteString(ascii)
		}
	}
	words := strings.FieldsFunc(b.String(), func(r rune) bool { return r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return strings.ToLower(strings.Join(words, "-")), ""
}

func digit(r rune) bool { return r >= '0' && r <= '9' }

// dollarsToWords is for a $ and any amount after it that spaces or an end of the name
// are around. Another stays, and no slug has one in it.
func dollarsToWords(s string) string {
	words := strings.FieldsFunc(s, unicode.IsSpace)
	for i, word := range words {
		m := amount.FindStringSubmatch(word)
		if m == nil || m[1] == "" && m[2] != "" {
			continue
		}
		words[i] = strings.TrimSpace(m[1] + " dollars")
		if m[2] != "" {
			words[i] += " " + m[2] + " cents"
		}
	}
	return strings.Join(words, " ")
}

// periodsToWords is for a period between two characters that aren't spaces, for three
// or more in a row, and for those of an abbreviation of single letters, which go.
// Whether U.S.A, with none at its end, is one isn't said.
func periodsToWords(s string) (words, unclear string) {
	for {
		at := abbreviation.FindStringSubmatchIndex(s)
		if at == nil {
			break
		}
		letters := s[at[4]:at[5]]
		if !strings.HasSuffix(letters, ".") {
			return "", "abbreviation without a last period"
		}
		s = s[:at[4]] + strings.ReplaceAll(letters, ".", "") + s[at[5]:]
	}
	s = periods.ReplaceAllString(s, strings.Repeat(" dot ", 3))
	var b strings.Builder
	was := []rune(s)
	for i, r := range was {
		if r == '.' && i > 0 && i+1 < len(was) && !unicode.IsSpace(was[i-1]) && !unicode.IsSpace(was[i+1]) {
			b.WriteString(" dot ")
			continue
		}
		b.WriteRune(r)
	}
	return b.String(), ""
}

// toASCII is the closest a character has. The page has it for accents, by an example,
// for "most emoji", which have none, and for two symbols that become nothing. What
// else there is it doesn't list, so it isn't known here.
func toASCII(r rune) (string, bool) {
	switch {
	case r < unicode.MaxASCII:
		return string(r), true
	case unicode.IsSpace(r):
		return " ", true
	case r == '♥' || r == '✅':
		return "", true
	case r >= 0x1F300 && r <= 0x1FAFF: // the blocks of emoji alone
		return "-", true
	}
	var out []rune
	for _, part := range norm.NFD.String(string(r)) {
		if !unicode.Is(unicode.Mn, part) {
			out = append(out, part)
		}
	}
	return string(out), !slices.ContainsFunc(out, func(r rune) bool { return r > unicode.MaxASCII })
}
