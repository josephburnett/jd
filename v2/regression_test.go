package jd

import (
	"fmt"
	"math"
	"runtime"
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
