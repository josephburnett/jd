package jd

import (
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

func TestDebug(t *testing.T) {
	fuzz(t, `0`, ``)
}

// allocatedBytes returns the bytes allocated while running f.
func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestLongMergePathPatch(t *testing.T) {
	const depth = 10000
	diff, err := ReadDiffString(
		`@ [["MERGE"]` + strings.Repeat(`,"a"`, depth) + "]\n+ 1\n")
	if err != nil {
		t.Fatalf("wanted no error. got %v", err)
	}
	var want JsonNode = jsonNumber(1)
	for i := 0; i < depth; i++ {
		want = jsonObject{"a": want}
	}
	for name, doc := range map[string]JsonNode{"1": jsonNumber(1), "void": voidNode{}} {
		var got JsonNode
		alloc := allocatedBytes(func() {
			got, err = doc.Patch(diff)
		})
		if err != nil {
			t.Fatalf("wanted no error. got %v", err)
		}
		if !got.Equals(want) {
			t.Errorf("patch of %v did not produce %v nested objects", name, depth)
		}
		// Copying the path at every level allocates over 1 GB.
		if alloc > 100<<20 {
			t.Errorf("patch of %v allocated %v MB. want under 100 MB", name, alloc>>20)
		}
	}
}

func TestLongPathPatchError(t *testing.T) {
	p := path{jsonArray{jsonString(MERGE.string())}}
	for i := 0; i < maxPathLength+1; i++ {
		p = append(p, jsonString("a"))
	}
	d := Diff{{
		Path:      p,
		NewValues: []JsonNode{jsonNumber(1)},
	}}
	for name, doc := range map[string]JsonNode{"{}": jsonObject{}, "1": jsonNumber(1), "void": voidNode{}} {
		if _, err := doc.Patch(d); err == nil {
			t.Errorf("wanted error patching %v with a MERGE path of %v elements. got none", name, maxPathLength+1)
		}
	}
}
