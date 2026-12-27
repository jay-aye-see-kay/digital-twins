package countdomain

import (
	"cmp"
	"slices"
)

// Split shares a day's downloads out by weight, to whole numbers that add up to it: the
// largest remainders get what is left over, and of equal ones the later in the list, which
// is of versions as they were published.
func Split(downloads int64, weights []int64) []int64 {
	var all int64
	for _, w := range weights {
		all += w
	}
	out := make([]int64, len(weights))
	if all == 0 {
		return out
	}
	order, left := make([]int, len(weights)), downloads
	for i, w := range weights { // MaxDownloads and MaxWeight keep the product in its bounds
		out[i] = downloads * w / all
		left -= out[i]
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int {
		return cmp.Or(cmp.Compare(downloads*weights[j]%all, downloads*weights[i]%all), cmp.Compare(j, i))
	})
	for _, i := range order[:left] {
		out[i]++
	}
	return out
}
