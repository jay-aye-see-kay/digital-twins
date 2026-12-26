package rest

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Pagination, as GitHub does it (observed 2026-11-29 against the test org
// with five-row listings, so the rules below are generalised from small cases).
const (
	defaultPerPage = 30
	maxPerPage     = 100
)

// pagination is a request's page and per_page after GitHub's rules:
//
//   - per_page is a whole number from 1, capped at 100; anything else (0, a
//     negative, "abc", "1.5") is the default of 30, and so is no value;
//   - page is a whole number from 1; anything else ("0", "-3", "2x", none) is
//     page 1, leading zeros allowed;
//   - a page too large for 64 bits is a 422.
type pagination struct {
	page, perPage int64
}

const errPageTooLarge = "Pagination exceeds maximum limit of 9223372036854775807"

const paginationDocs = "https://docs.github.com/rest/guides/using-pagination-in-the-rest-api"

// paginate reads the two query values. A value is the empty string when the
// parameter wasn't sent.
func (x *exchange) paginate(perPage, page string) (pagination, error) {
	p := pagination{page: 1, perPage: defaultPerPage}
	if n, ok := wholeNumber(perPage); ok && n >= 1 {
		p.perPage = min(n, maxPerPage)
	}
	if s := strings.TrimSpace(page); s != "" && allDigits(s) {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return p, x.failDocs(http.StatusUnprocessableEntity, errPageTooLarge, paginationDocs)
		}
		if n >= 1 {
			p.page = n
		}
	}
	return p, nil
}

// wholeNumber parses a non-negative decimal integer, with surrounding spaces
// allowed (observed: "%201" is 1).
func wholeNumber(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" || !allDigits(s) {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

func allDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

// args is the window for the projection: REST's offset mode.
func (p pagination) args() projection.PageArgs {
	offset := math.MaxInt32 // a page so far out is empty whatever the size
	if (p.page - 1) <= math.MaxInt32/p.perPage {
		offset = int((p.page - 1) * p.perPage)
	}
	return projection.PageArgs{Size: int(p.perPage), Offset: offset}
}

// link is the Link header for a page of a listing of total rows, whose path
// (without the host) is path. The query is the one the request sent, in its
// order, with page replaced or appended. Observed 2026-11-29:
//
//   - rels come in the order prev, next, last, first, and only those that
//     apply: prev and first from page 2, next before the last page, and last
//     whenever the page isn't the last (beyond the end too);
//   - a page beyond the last has prev pointing at the last page, not page-1;
//   - no rows, no header;
//   - the listing's own path is not the request's: /orgs/{org}/x is
//     /organizations/{id}/x, /repos/{o}/{r}/x is /repositories/{id}/x and
//     /users/{u}/repos is /user/{id}/repos.
func (x *exchange) link(path string, p pagination, total int) string {
	if total == 0 {
		return ""
	}
	last := max(1, (int64(total)+p.perPage-1)/p.perPage)
	var rels []string
	add := func(rel string, page int64) {
		rels = append(rels, fmt.Sprintf("<%s>; rel=%q", x.api+path+"?"+x.queryWithPage(page), rel))
	}
	if p.page > 1 {
		add("prev", min(p.page-1, last))
	}
	if p.page < last {
		add("next", p.page+1)
	}
	if p.page != last {
		add("last", last)
	}
	if p.page > 1 {
		add("first", 1)
	}
	return strings.Join(rels, ", ")
}

// queryWithPage re-encodes the request's query with page set: parameters in
// the order they first appeared, the last value of a repeated one winning
// (observed), and page appended if the request had none.
func (x *exchange) queryWithPage(page int64) string {
	return x.queryWith([][2]string{{"page", strconv.FormatInt(page, 10)}})
}

// queryWith re-encodes the request's query as queryWithPage does, with each
// of set's names given its value in turn (in place, or appended if absent)
// and the drop names removed.
func (x *exchange) queryWith(set [][2]string, drop ...string) string {
	var keys []string
	vals := map[string]string{}
	for part := range strings.SplitSeq(x.rawQuery, "&") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		k, err := url.QueryUnescape(k)
		if err != nil {
			continue
		}
		v, err = url.QueryUnescape(v)
		if err != nil {
			continue
		}
		if _, seen := vals[k]; !seen {
			keys = append(keys, k)
		}
		vals[k] = v
	}
	for _, kv := range set {
		if _, ok := vals[kv[0]]; !ok {
			keys = append(keys, kv[0])
		}
		vals[kv[0]] = kv[1]
	}
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		if slices.Contains(drop, k) {
			continue
		}
		pairs = append(pairs, url.QueryEscape(k)+"="+url.QueryEscape(vals[k]))
	}
	return strings.Join(pairs, "&")
}

// flag reads a query parameter that is true or false, nil when it isn't sent. What
// GitHub makes of another value isn't known.
func (x *exchange) flag(name string, v oas.OptString) (*bool, error) {
	if !v.Set {
		return nil, nil //nolint:nilnil // not sent is an answer
	}
	is := v.Value == "true"
	if !is && v.Value != "false" {
		return nil, x.notImplemented("GitHub's answer to " + name + "=" + v.Value)
	}
	return &is, nil
}
