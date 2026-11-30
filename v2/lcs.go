package jd

// LCS provides functions to calculate Longest Common Subsequence (LCS)
// values from two arbitrary arrays.

import (
	"context"
)

// lcs is the interface to calculate the LCS of two arrays.
type lcs interface {
	// Values calculates the LCS value of the two arrays.
	Values() (values []JsonNode)
	// ValueContext is a context aware version of Values()
	ValuesContext(ctx context.Context) (values []JsonNode, err error)
	// IndexPairs calculates paris of indices which have the same value in LCS.
	IndexPairs() (pairs []indexPair)
	// IndexPairsContext is a context aware version of IndexPairs()
	IndexPairsContext(ctx context.Context) (pairs []indexPair, err error)
	// Length calculates the length of the LCS.
	Length() (length int)
	// LengthContext is a context aware version of Length()
	LengthContext(ctx context.Context) (length int, err error)
}

// indexPair represents an pair of indeices in the Left and Right arrays found in the LCS value.
type indexPair struct {
	Left  int
	Right int
}

type lcsRow struct {
	first int
	cells []int
}

func (row lcsRow) at(x int) int {
	i := x - row.first
	if i < 0 || i >= len(row.cells) {
		return 0
	}
	return row.cells[i]
}

type lcsImpl struct {
	left    []JsonNode
	right   []JsonNode
	options *options
	/* for caching */
	table      []lcsRow
	indexPairs []indexPair
	values     []JsonNode
}

// newLcs creates a new LCS calculator from two arrays.
func newLcs(left, right []JsonNode) lcs {
	return newLcsWithOptions(left, right, newOptions([]Option{}))
}

// newLcsWithOptions creates a new LCS calculator from two arrays with options.
func newLcsWithOptions(left, right []JsonNode, opts *options) lcs {
	return &lcsImpl{
		left:       left,
		right:      right,
		options:    opts,
		table:      nil,
		indexPairs: nil,
		values:     nil,
	}
}

// Equal elements at the ends are a lower bound on the length of the LCS.
func (lcs *lcsImpl) commonEnds(ctx context.Context) int {
	if len(lcs.options.apply) != 0 || len(lcs.options.retain) != 0 {
		return 0 // Path-specific equality can depend on the index being compared.
	}
	left, right := lcs.left, lcs.right
	shorter := min(len(left), len(right))
	prefix := 0
	for prefix < shorter && ctx.Err() == nil && left[prefix].Equals(right[prefix]) {
		prefix++
	}
	suffix := 0
	for suffix < shorter-prefix && ctx.Err() == nil && left[len(left)-1-suffix].Equals(right[len(right)-1-suffix]) {
		suffix++
	}
	return prefix + suffix
}

func (lcs *lcsImpl) calcTable(ctx context.Context) (table []lcsRow, err error) {
	if lcs.table != nil {
		return lcs.table, nil
	}

	common := lcs.commonEnds(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// An optimal path can skip at most this many elements from either side.
	// Scores outside that band cannot contribute to the final subsequence.
	leftSkips, rightSkips := len(lcs.left)-common, len(lcs.right)-common
	table = make([]lcsRow, len(lcs.right)+1)
	for y := 1; y < len(table); y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		first := max(0, y-rightSkips)
		last := min(len(lcs.left), y+leftSkips)
		row := lcsRow{first: first, cells: make([]int, last-first+1)}
		table[y] = row
		prev := table[y-1]
		for x := max(1, first); x <= last; x++ {
			increment := 0
			// Use options-aware equality check with path-specific refinement
			leftIndex := x - 1
			rightIndex := y - 1

			// Refine options for the specific left index to handle PathOptions
			refinedOpts := refine(lcs.options, PathIndex(leftIndex))
			allOpts := append(refinedOpts.apply, refinedOpts.retain...)

			if lcs.left[leftIndex].Equals(lcs.right[rightIndex], allOpts...) {
				increment = 1
			}
			row.cells[x-first] = max(prev.at(x-1)+increment, row.at(x-1), prev.at(x))
		}
	}

	lcs.table = table
	return table, nil
}

// Length implements lcs.Length()
func (lcs *lcsImpl) Length() (length int) {
	length, _ = lcs.LengthContext(context.Background())
	return length
}

// LengthContext implements lcs.LengthContext()
func (lcs *lcsImpl) LengthContext(ctx context.Context) (length int, err error) {
	table, err := lcs.calcTable(ctx)
	if err != nil {
		return 0, err
	}
	return table[len(lcs.right)].at(len(lcs.left)), nil
}

// IndexPairs implements lcs.IndexPairs()
func (lcs *lcsImpl) IndexPairs() (pairs []indexPair) {
	pairs, _ = lcs.IndexPairsContext(context.Background())
	return pairs
}

// IndexPairsContext implements lcs.IndexPairsContext()
func (lcs *lcsImpl) IndexPairsContext(ctx context.Context) (pairs []indexPair, err error) {
	if lcs.indexPairs != nil {
		return lcs.indexPairs, nil
	}

	table, err := lcs.calcTable(ctx)
	if err != nil {
		return nil, err
	}

	pairs = make([]indexPair, table[len(lcs.right)].at(len(lcs.left)))

	for x, y := len(lcs.left), len(lcs.right); x > 0 && y > 0; {
		if lcs.left[x-1].Equals(lcs.right[y-1]) {
			pairs[table[y].at(x)-1] = indexPair{Left: x - 1, Right: y - 1}
			x--
			y--
		} else {
			if table[y].at(x-1) >= table[y-1].at(x) {
				x--
			} else {
				y--
			}
		}
	}

	lcs.indexPairs = pairs

	return pairs, nil
}

// Values implements lcs.Values()
func (lcs *lcsImpl) Values() (values []JsonNode) {
	values, _ = lcs.ValuesContext(context.Background())
	return values
}

// ValuesContext implements lcs.ValuesContext()
func (lcs *lcsImpl) ValuesContext(ctx context.Context) (values []JsonNode, err error) {
	if lcs.values != nil {
		return lcs.values, nil
	}

	pairs, err := lcs.IndexPairsContext(ctx)
	if err != nil {
		return nil, err
	}

	values = make([]JsonNode, len(pairs))
	for i, pair := range pairs {
		values[i] = lcs.left[pair.Left]
	}
	lcs.values = values

	return values, nil
}
