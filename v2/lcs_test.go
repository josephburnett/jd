package jd

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// Helper function to convert interface{} slice to JsonNode slice
func toJsonNodes(values []interface{}) []JsonNode {
	nodes := make([]JsonNode, len(values))
	for i, v := range values {
		node, _ := NewJsonNode(v)
		nodes[i] = node
	}
	return nodes
}

type countedNumber struct {
	jsonNumber
	comparisons *int
}

func (n countedNumber) Equals(other JsonNode, _ ...Option) bool {
	(*n.comparisons)++
	return n.jsonNumber == other.(countedNumber).jsonNumber
}

func TestLCSLocalizedChange(t *testing.T) {
	const size = 1200
	comparisons := 0
	left, right := make([]JsonNode, size), make([]JsonNode, size)
	for i := range left {
		left[i] = countedNumber{jsonNumber(i), &comparisons}
		right[i] = left[i]
	}
	// Repeating the preceding value makes two alignments equally long.
	const changed = size / 2
	right[changed] = right[changed-1]
	pairs := newLcs(left, right).IndexPairs()
	if len(pairs) != size-1 || pairs[changed-1] != (indexPair{changed - 1, changed}) {
		t.Fatalf("unexpected LCS for a single replacement: %v", pairs)
	}
	if comparisons > 6*size {
		t.Fatalf("one change in %d elements took %d comparisons", size, comparisons)
	}
}

func TestLCS(t *testing.T) {
	cases := []struct {
		left       []JsonNode
		right      []JsonNode
		indexPairs []indexPair
		values     []JsonNode
		length     int
		options    []Option
	}{
		{
			left:       toJsonNodes([]interface{}{1, 2, 3}),
			right:      toJsonNodes([]interface{}{2, 3}),
			indexPairs: []indexPair{{1, 0}, {2, 1}},
			values:     toJsonNodes([]interface{}{2, 3}),
			length:     2,
		},
		{
			left:       toJsonNodes([]interface{}{2, 3}),
			right:      toJsonNodes([]interface{}{1, 2, 3}),
			indexPairs: []indexPair{{0, 1}, {1, 2}},
			values:     toJsonNodes([]interface{}{2, 3}),
			length:     2,
		},
		{
			left:       toJsonNodes([]interface{}{2, 3}),
			right:      toJsonNodes([]interface{}{2, 5, 3}),
			indexPairs: []indexPair{{0, 0}, {1, 2}},
			values:     toJsonNodes([]interface{}{2, 3}),
			length:     2,
		},
		{
			left:       toJsonNodes([]interface{}{2, 3, 3}),
			right:      toJsonNodes([]interface{}{2, 5, 3}),
			indexPairs: []indexPair{{0, 0}, {2, 2}},
			values:     toJsonNodes([]interface{}{2, 3}),
			length:     2,
		},
		{
			left:       toJsonNodes([]interface{}{1, 2, 5, 3, 1, 1, 5, 8, 3}),
			right:      toJsonNodes([]interface{}{1, 2, 3, 3, 4, 4, 5, 1, 6}),
			indexPairs: []indexPair{{0, 0}, {1, 1}, {2, 6}, {4, 7}},
			values:     toJsonNodes([]interface{}{1, 2, 5, 1}),
			length:     4,
		},
		{
			left:       toJsonNodes([]interface{}{}),
			right:      toJsonNodes([]interface{}{2, 5, 3}),
			indexPairs: []indexPair{},
			values:     toJsonNodes([]interface{}{}),
			length:     0,
		},
		{
			left:       toJsonNodes([]interface{}{3, 4}),
			right:      toJsonNodes([]interface{}{}),
			indexPairs: []indexPair{},
			values:     toJsonNodes([]interface{}{}),
			length:     0,
		},
		{
			left:       toJsonNodes([]interface{}{"foo"}),
			right:      toJsonNodes([]interface{}{"baz", "foo"}),
			indexPairs: []indexPair{{0, 1}},
			values:     toJsonNodes([]interface{}{"foo"}),
			length:     1,
		},
		{
			left:       toJsonNodes([]interface{}{int(byte('T')), int(byte('G')), int(byte('A')), int(byte('G')), int(byte('T')), int(byte('A'))}),
			right:      toJsonNodes([]interface{}{int(byte('G')), int(byte('A')), int(byte('T')), int(byte('A'))}),
			indexPairs: []indexPair{{1, 0}, {2, 1}, {4, 2}, {5, 3}},
			values:     toJsonNodes([]interface{}{int(byte('G')), int(byte('A')), int(byte('T')), int(byte('A'))}),
			length:     4,
		},
		{
			// Matches found with options must be walked back with options.
			left:       toJsonNodes([]interface{}{1.0, 2.0}),
			right:      toJsonNodes([]interface{}{1.1, 2.1}),
			indexPairs: []indexPair{{0, 0}, {1, 1}},
			values:     toJsonNodes([]interface{}{1.0, 2.0}),
			length:     2,
			options:    []Option{Precision(0.2)},
		},
		{
			// Negative precision makes nothing equal.
			left:       toJsonNodes([]interface{}{1, 2}),
			right:      toJsonNodes([]interface{}{1}),
			indexPairs: []indexPair{},
			values:     toJsonNodes([]interface{}{}),
			length:     0,
			options:    []Option{Precision(-1)},
		},
		{
			left:       toJsonNodes([]interface{}{1, 2}),
			right:      toJsonNodes([]interface{}{1}),
			indexPairs: []indexPair{},
			values:     toJsonNodes([]interface{}{}),
			length:     0,
			options:    []Option{PathOption(Path{PathIndex(0)}, Precision(-1))},
		},
	}

	for i, c := range cases {
		lcs := newLcsWithOptions(c.left, c.right, newOptions(c.options))

		actualPairs := lcs.IndexPairs()
		if !reflect.DeepEqual(actualPairs, c.indexPairs) {
			t.Errorf("test case %d failed at index pair, actual: %#v, expected: %#v", i, actualPairs, c.indexPairs)
		}

		actualValues := lcs.Values()
		if !reflect.DeepEqual(actualValues, c.values) {
			t.Errorf("test case %d failed at values, actual: %#v, expected: %#v", i, actualValues, c.values)
		}

		actualLength := lcs.Length()
		if actualLength != c.length {
			t.Errorf("test case %d failed at length, actual: %d, expected: %d", i, actualLength, c.length)
		}
	}
}

func TestLCSContextCancellation(t *testing.T) {
	comparisons := 0
	left := []JsonNode{countedNumber{1, &comparisons}}
	right := []JsonNode{countedNumber{1, &comparisons}}

	lcs := newLcs(left, right)

	// Pre-cancelled context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := lcs.IndexPairsContext(ctx)
	if err == nil {
		t.Fatal("expected error from cancelled context")
	}

	lcs2 := newLcs(left, right)
	_, err = lcs2.ValuesContext(ctx)
	if err == nil {
		t.Fatal("expected error from cancelled context")
	}
	if comparisons != 0 {
		t.Fatalf("cancelled LCS compared %d elements", comparisons)
	}
}

func TestContextCancel(t *testing.T) {
	leftRaw := make([]interface{}, 100000) // takes over 1 sec
	rightRaw := make([]interface{}, 100000)
	rightRaw[0] = 1
	rightRaw[len(rightRaw)-1] = 1
	left := toJsonNodes(leftRaw)
	right := toJsonNodes(rightRaw)
	lcs := newLcs(left, right)

	ctx, cancel := context.WithCancel(context.Background())

	go func() {
		time.Sleep(time.Second)
		cancel()
	}()

	_, err := lcs.LengthContext(ctx)
	if err != context.Canceled {
		t.Fatalf("unexpected err: %s", err)
	}
}

func TestLCSValuesCached(t *testing.T) {
	a := []JsonNode{jsonString("a"), jsonString("b"), jsonString("c")}
	b := []JsonNode{jsonString("b"), jsonString("c"), jsonString("d")}
	l := newLcs(a, b)
	v1 := l.Values()
	v2 := l.Values()
	if len(v1) != len(v2) {
		t.Fatalf("cached values length mismatch: %d vs %d", len(v1), len(v2))
	}
	for i := range v1 {
		if !v1[i].Equals(v2[i]) {
			t.Errorf("cached value mismatch at index %d", i)
		}
	}
}
