package jd

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"testing"
)

func TestIssue25(t *testing.T) {
	// https://github.com/josephburnett/jd/issues/25
	aNode, _ := ReadYamlString(`
apiVersion: apps/v1
kind: Deployment
metadata:
  labels:
    app: nginx
  name: nginx-deployment
spec:
  replicas: 3
  selector:
    matchLabels:
      app: nginx
  template:
    metadata:
      labels:
        app: nginx
    spec:
      containers:
      - image: nginx:1.14.2
        name: nginx
        ports:
        - containerPort: 8080
`)
	patch, _ := ReadDiffString(`
@ ["spec","template","spec","containers",{"name":"nginx"},"ports",0]
- 8080
+ 8081
`)
	_, err := aNode.Patch(patch)
	if err != nil {
		t.Errorf("wanted no err. got %v", err)
	}
}

func TestIssue112(t *testing.T) {
	// https://github.com/josephburnett/jd/issues/112
	// Arrays with more than 10 elements triggered the Myers diff
	// algorithm which had an off-by-one in its backtracking logic.
	ctx := newTestContext(t)
	checkDiff(ctx,
		`{"key1":["v01","v02","v03","v04","v05","v06","v07","v08","v09","v10","v11"]}`,
		`{"key1":["v01","v02","v03","v04","v05","v06","v07","v08","v09","v10","v11 "]}`,
		`@ ["key1",10]`,
		`  "v10"`,
		`- "v11"`,
		`+ "v11 "`,
		`]`,
	)
}

func TestDebug(t *testing.T) {
	fuzz(t, `0`, ``, 0)
}

// bytesAllocated returns the number of bytes allocated on the heap
// while running f.
func bytesAllocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// nestedObject returns depth objects nested under key "a" around leaf.
func nestedObject(depth int, leaf JsonNode) JsonNode {
	n := leaf
	for i := 0; i < depth; i++ {
		n = jsonObject{"a": n}
	}
	return n
}

func TestDiffDeeplyNestedObjects(t *testing.T) {
	// Diffing used to render every visited subtree to JSON for a
	// debug log that was never printed, making this quadratic in
	// time and memory (seconds and gigabytes at depth 1000).
	const depth = 1000
	a := nestedObject(depth, jsonNumber(1))
	b := nestedObject(depth, jsonNumber(2))
	var d Diff
	allocs := testing.AllocsPerRun(1, func() {
		d = a.Diff(b)
	})
	if len(d) != 1 || len(d[0].Path) != depth {
		t.Fatalf("wanted 1 diff element with a path of %v. got %v elements", depth, len(d))
	}
	if allocs > 100*depth {
		t.Errorf("wanted at most %v allocations. got %v", 100*depth, allocs)
	}
}

func TestDiffNonFiniteNumber(t *testing.T) {
	// Diff used to render nodes to JSON for a debug log, which
	// panics on NaN and infinity.
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		a := jsonObject{"a": jsonNumber(f)}
		b := jsonObject{"a": jsonNumber(1)}
		d := a.Diff(b)
		if len(d) != 1 {
			t.Errorf("wanted 1 diff element for %v. got %v", f, len(d))
		}
	}
}

func TestReadPatchManyAddsOnOnePath(t *testing.T) {
	// Coalescing adds on the same path used to copy every add
	// collected so far, which is quadratic (seconds and gigabytes
	// for 20000 adds).
	const n = 20000
	ops := make([]string, n)
	for i := range ops {
		ops[i] = fmt.Sprintf(`{"op":"add","path":"/a/0","value":%v}`, i)
	}
	patch := "[" + strings.Join(ops, ",") + "]"
	var d Diff
	var err error
	bytes := bytesAllocated(func() {
		d, err = ReadPatchString(patch)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(d) != 1 || len(d[0].Add) != n {
		t.Fatalf("wanted 1 diff element with %v adds. got %v elements", n, len(d))
	}
	if !d[0].Add[0].Equals(jsonNumber(n-1)) || !d[0].Add[n-1].Equals(jsonNumber(0)) {
		t.Errorf("wanted adds in reverse order. got %v first and %v last", d[0].Add[0], d[0].Add[n-1])
	}
	if bytes > 200<<20 {
		t.Errorf("wanted at most 200 MB allocated. got %v MB", bytes>>20)
	}
}

// longKeyPath returns a path of n "a" keys.
func longKeyPath(n int) Path {
	p := make(Path, n)
	for i := range p {
		p[i] = PathKey("a")
	}
	return p
}

func TestMergePatchLongPath(t *testing.T) {
	// Merge patching used to copy the path behind at every level,
	// which is quadratic in the path length (seconds and gigabytes
	// for 10000 elements).
	const n = 10000
	d := Diff{{
		Metadata: Metadata{Merge: true},
		Path:     longKeyPath(n),
		Add:      []JsonNode{jsonNumber(1)},
	}}
	want := nestedObject(n, jsonNumber(1))
	for _, start := range []JsonNode{jsonNumber(2), voidNode{}, jsonObject{}} {
		var got JsonNode
		var err error
		bytes := bytesAllocated(func() {
			got, err = start.Patch(d)
		})
		if err != nil {
			t.Fatal(err)
		}
		if !got.Equals(want) {
			t.Errorf("wrong result patching %T", start)
		}
		if bytes > 100<<20 {
			t.Errorf("wanted at most 100 MB allocated patching %T. got %v MB", start, bytes>>20)
		}
	}
}

func TestReadMergeDeeplyNested(t *testing.T) {
	// Reading a merge patch used to copy the path at every level,
	// which is quadratic in the depth (gigabytes for 9999 levels).
	const depth = 9999
	s := strings.Repeat(`{"a":`, depth) + "1" + strings.Repeat("}", depth)
	var d Diff
	var err error
	bytes := bytesAllocated(func() {
		d, err = ReadMergeString(s)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(d) != 1 || len(d[0].Path) != depth {
		t.Fatalf("wanted 1 diff element with a path of %v. got %v elements", depth, len(d))
	}
	if bytes > 100<<20 {
		t.Errorf("wanted at most 100 MB allocated. got %v MB", bytes>>20)
	}
}

func TestReadMergeSiblingPaths(t *testing.T) {
	// Sibling keys share a path prefix. Each diff element must keep
	// its own path.
	d, err := ReadMergeString(`{"a":{"b":1,"c":{"d":2,"e":{}},"f":null},"g":3}`)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, de := range d {
		got = append(got, de.Path.JsonNode().Json())
	}
	sort.Strings(got)
	want := []string{
		`["a","b"]`,
		`["a","c","d"]`,
		`["a","c","e"]`,
		`["a","f"]`,
		`["g"]`,
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("wanted paths %v. got %v", want, got)
	}
}

func TestPathTooLong(t *testing.T) {
	// A merge patch with a long enough path builds a document so deep
	// that patching or rendering it overflows the stack, which is
	// fatal. Paths longer than encoding/json's nesting limit are
	// rejected everywhere a path enters.
	tooLong := maxPathLength + 1
	keys := strings.TrimSuffix(strings.Repeat(`"a",`, tooLong), ",")

	_, err := ReadDiffString("^ \"MERGE\"\n@ [" + keys + "]\n+ 1\n")
	if err == nil {
		t.Error("wanted ReadDiffString error for a path that is too long")
	}

	pointer := strings.Repeat("/a", tooLong)
	_, err = ReadPatchString(`[{"op":"add","path":"` + pointer + `","value":1}]`)
	if err == nil {
		t.Error("wanted ReadPatchString error for a path that is too long")
	}

	_, err = ReadOptionsString(`[{"@":[` + keys + `],"^":["SET"]}]`)
	if err == nil {
		t.Error("wanted ReadOptionsString error for a path that is too long")
	}

	d := Diff{{
		Metadata: Metadata{Merge: true},
		Path:     longKeyPath(tooLong),
		Add:      []JsonNode{jsonNumber(1)},
	}}
	for _, start := range []JsonNode{jsonObject{}, jsonNumber(1), voidNode{}} {
		_, err = start.Patch(d)
		if err == nil {
			t.Errorf("wanted Patch error on %T for a path that is too long", start)
		}
	}
}

func TestMyersLongEditDistance(t *testing.T) {
	// Myers' diff kept a copy of the whole V array for every edit
	// step, so memory grew with the edit distance times the list
	// lengths (a fatal out-of-memory for 999 vs 16001 elements). Past
	// a limit it now falls back to replacing everything between the
	// common prefix and suffix.
	a := make(jsonList, 999)
	for i := range a {
		a[i] = jsonNumber(i)
	}
	b := make(jsonList, 4001)
	for i := range b {
		b[i] = jsonNumber(-1 - i)
	}
	b[0] = jsonNumber(0)      // common prefix
	b[2000] = jsonNumber(500) // common element in the middle
	b[4000] = jsonNumber(998) // common suffix
	var d Diff
	bytes := bytesAllocated(func() {
		d = a.Diff(b)
	})
	got, err := a.Patch(d)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equals(b) {
		t.Errorf("patch did not round trip")
	}
	if len(d) != 1 || d[0].Path.JsonNode().Json() != `[1]` {
		t.Errorf("wanted one diff element after the common prefix. got %v", d.Render())
	}
	if bytes > 100<<20 {
		t.Errorf("wanted at most 100 MB allocated. got %v MB", bytes>>20)
	}
}

func TestMyersManyMatches(t *testing.T) {
	// Building the Myers edit list used to prepend every edit,
	// copying the list each time. Below the trace limit the edits
	// are still minimal.
	a := make(jsonList, 999)
	b := make(jsonList, 0, 1998)
	for i := range a {
		a[i] = jsonNumber(i)
		b = append(b, jsonNumber(i), jsonNumber(-1-i))
	}
	var d Diff
	bytes := bytesAllocated(func() {
		d = a.Diff(b)
	})
	got, err := a.Patch(d)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equals(b) {
		t.Errorf("patch did not round trip")
	}
	adds := 0
	for _, de := range d {
		adds += len(de.Add)
		if len(de.Remove) != 0 {
			t.Fatalf("wanted only additions. got %v", de.Render())
		}
	}
	if adds != 999 {
		t.Errorf("wanted 999 additions. got %v", adds)
	}
	if bytes > 50<<20 {
		t.Errorf("wanted at most 50 MB allocated. got %v MB", bytes>>20)
	}
}

func TestIssue135(t *testing.T) {
	// https://github.com/josephburnett/jd/issues/135
	// RFC 6902 section 4.1: an "add" with an empty path replaces
	// the whole document.
	for _, tc := range []struct {
		doc   string
		patch string
		want  string
	}{
		{`{"foo":"bar"}`, `[{"op":"add","path":"","value":{"baz":"qux"}}]`, `{"baz":"qux"}`},
		{`[1,2]`, `[{"op":"add","path":"","value":{"baz":"qux"}}]`, `{"baz":"qux"}`},
		{`{"foo":"bar"}`, `[{"op":"add","path":"","value":[1,2]}]`, `[1,2]`},
	} {
		node, err := ReadJsonString(tc.doc)
		if err != nil {
			t.Fatal(err)
		}
		d, err := ReadPatchString(tc.patch)
		if err != nil {
			t.Fatal(err)
		}
		got, err := node.Patch(d)
		if err != nil {
			t.Fatalf("doc %v patch %v: wanted no err. got %v", tc.doc, tc.patch, err)
		}
		want, err := ReadJsonString(tc.want)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Equals(want) {
			t.Errorf("doc %v patch %v: wanted %v. got %v", tc.doc, tc.patch, want.Json(), got.Json())
		}
	}
}
