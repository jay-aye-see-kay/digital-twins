package rest

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

const (
	defaultPerPage = 30
	maxPerPage     = 100
)

// page is the page of a list that a request asks for.
type page struct{ number, size int }

// page reads page and per_page. The pages give the defaults and the maximum, and not
// what is done with a value that isn't one: the default, and the maximum for one
// above it (believed; K24).
func (x *exchange) page() page {
	number := func(name string, otherwise int) int {
		if n, err := strconv.Atoi(x.query.Get(name)); err == nil && n > 0 {
			return n
		}
		return otherwise
	}
	return page{number: number("page", 1), size: min(number("per_page", defaultPerPage), maxPerPage)}
}

// args is the page's window of the projection's listing.
func (p page) args() projection.PageArgs {
	offset := math.MaxInt32 // past any end
	if p.number-1 <= offset/p.size {
		offset = (p.number - 1) * p.size
	}
	return projection.PageArgs{Size: p.size, Offset: offset}
}

// link sets the Link header of a page of a list that has total things: "zero or more
// of next, prev, first and last", each where it leads somewhere (believed). The
// address is the request's with another page.
func (x *exchange) link(p page, total int) {
	last := max(1, (total+p.size-1)/p.size)
	var rels []string
	add := func(ok bool, rel string, number int) {
		if !ok {
			return
		}
		x.query.Set("page", strconv.Itoa(number))
		rels = append(rels, fmt.Sprintf(`<%s%s?%s>; rel=%q`, x.api, x.path, x.query.Encode(), rel))
	}
	add(p.number < last, "next", p.number+1)
	add(p.number > 1, "prev", min(p.number-1, last))
	add(p.number > 1, "first", 1)
	add(p.number < last, "last", last)
	if len(rels) > 0 {
		x.header.Set("Link", strings.Join(rels, ", "))
	}
}
