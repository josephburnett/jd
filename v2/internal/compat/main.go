// Command compat checks that two builds of the jd command behave the
// same. It runs both over a corpus of JSON and YAML documents, diffs and
// malformed inputs, in every format and with every kind of option, and
// compares standard output, standard error and the exit code.
//
// Usage: go run ./internal/compat -old /path/to/old/jd -new /path/to/new/jd
//
// It exits with 1 if any run differs in a way which is not expected. The
// expected differences are inputs the old build rejects because a YAML
// key is not a string or a YAML value is a timestamp, and diffs which
// use the syntax added for such keys and values.
//
// Some output depends on map iteration in both builds: the order of the
// elements translated from a merge patch, and which element an error
// names when a multiset patch does not apply. The first is compared in
// sorted order. The second is run until the builds give the same answer
// and counted apart.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var (
	oldBinary = flag.String("old", "", "The jd binary to compare against")
	newBinary = flag.String("new", "", "The jd binary to check")
	specDir   = flag.String("spec", "../spec/cases", "Directory of spec test cases to add to the corpus")
	random    = flag.Int("random", 150, "Number of generated documents")
	seed      = flag.Int64("seed", 1, "Seed of the generated documents")
	verbose   = flag.Bool("v", false, "Print every difference, expected or not")
)

type run struct {
	args  []string
	stdin string
}

type result struct {
	stdout string
	stderr string
	code   int
}

var (
	timestamp = regexp.MustCompile(`(?m)^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d `)
	// The old build rejects these inputs. Accepting them is the change.
	removedErrors = []string{"unsupported key type", "unsupported type time.Time"}
)

func execute(binary, dir string, r run) result {
	cmd := exec.Command(binary, r.args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(r.stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		code = -1
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		}
	}
	e := timestamp.ReplaceAllString(stderr.String(), "")
	// The usage message names the binary.
	e = strings.ReplaceAll(e, binary, "jd")
	if strings.HasPrefix(e, "panic: ") {
		// A stack trace has addresses. Keep the message.
		e = strings.SplitN(e, "\n", 2)[0]
	}
	out := stdout.String()
	for i, a := range r.args {
		if a == "-t" && i+1 < len(r.args) && r.args[i+1] == "merge2jd" {
			// The elements read from a merge patch are in the
			// order of map iteration. Compare them in sorted order.
			const header = "^ {\"Merge\":true}\n"
			elements := strings.Split(out, header)
			sort.Strings(elements)
			out = strings.Join(elements, header)
		}
	}
	return result{stdout: out, stderr: e, code: code}
}

type checker struct {
	dir string
	mu  sync.Mutex
	// counts
	same       int
	expected   int
	unstable   map[string]int
	unexpected []string
	sem        chan struct{}
	wg         sync.WaitGroup
}

// both runs the old and new builds and records whether they agree. It
// returns the old result so a caller can chain on its output.
func (c *checker) both(r run, expectNew bool) result {
	o := execute(*oldBinary, c.dir, r)
	n := execute(*newBinary, c.dir, r)
	unstable := false
	if o != n {
		// Some output depends on map iteration: the order of the
		// elements read from a merge patch, and which element an
		// error names. Run both builds until they give the same
		// answer. The run is then counted apart as unstable.
		olds := map[result]bool{o: true}
		news := map[result]bool{n: true}
		for i := 0; i < 40 && !unstable; i++ {
			olds[execute(*oldBinary, c.dir, r)] = true
			news[execute(*newBinary, c.dir, r)] = true
			for answer := range news {
				unstable = unstable || olds[answer]
			}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if o == n {
		c.same++
		return o
	}
	if unstable {
		c.unstable[signature(r)]++
		if *verbose {
			fmt.Printf("UNSTABLE jd %v\n", strings.Join(r.args, " "))
		}
		return o
	}
	removed := false
	for _, e := range removedErrors {
		if strings.Contains(o.stderr, e) {
			removed = true
		}
	}
	description := fmt.Sprintf("jd %v\n  old: exit %v stdout %q stderr %q\n  new: exit %v stdout %q stderr %q",
		strings.Join(r.args, " "), o.code, o.stdout, o.stderr, n.code, n.stdout, n.stderr)
	if removed || (expectNew && o.code == 2) {
		c.expected++
		if *verbose {
			fmt.Println("EXPECTED " + description)
		}
	} else {
		c.unexpected = append(c.unexpected, description)
	}
	return o
}

// signature is the kind of a run: its flags without the option values
// and file names.
func signature(r run) string {
	flags := []string{}
	for i, a := range r.args {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			if (a == "-f" || a == "-t") && i+1 < len(r.args) {
				flags = append(flags, r.args[i+1])
			}
		}
	}
	return strings.Join(flags, " ")
}

func (c *checker) async(f func()) {
	c.wg.Add(1)
	c.sem <- struct{}{}
	go func() {
		defer func() { <-c.sem; c.wg.Done() }()
		f()
	}()
}

func (c *checker) write(name, content string) string {
	if err := os.WriteFile(filepath.Join(c.dir, name), []byte(content), 0644); err != nil {
		panic(err)
	}
	return name
}

// Option sets for the command line. Each is tried in every format.
var optionSets = [][]string{
	{},
	{"-set"},
	{"-mset"},
	{"-setkeys", "id"},
	{"-setkeys", "id,name"},
	{"-precision", "0.01"},
	{"-color"},
	{"-color-words"},
	{"-opts", `["SET"]`},
	{"-opts", `[{"precision":0.5}]`},
	{"-opts", `[{"@":["a"],"^":["SET"]}]`},
	{"-opts", `[{"@":["a"],"^":["DIFF_OFF"]}]`},
	{"-opts", `[{"@":[],"^":["DIFF_OFF"]},{"@":["b"],"^":["DIFF_ON"]}]`},
	{"-opts", `[{"@":["items",{}],"^":[{"keys":["id"]}]}]`},
	{"-opts", `[{"@":["a",0],"^":["MULTISET"]}]`},
	{"-set", "-precision", "0.1"},
	{"-opts", `[{"bogus":1}]`},
}

var formats = []string{"jd", "patch", "merge"}

// pair checks diffing a and b and everything which follows from the
// diff: patching, and translating the diff to the other formats.
func (c *checker) pair(id string, a, b string, yaml bool) {
	ext := ".json"
	base := []string{}
	if yaml {
		ext = ".yaml"
		base = []string{"-yaml"}
	}
	fa := c.write(id+"-a"+ext, a)
	fb := c.write(id+"-b"+ext, b)
	for i, options := range optionSets {
		for _, format := range formats {
			args := append(append([]string{}, base...), options...)
			args = append(args, "-f", format, fa, fb)
			o := c.both(run{args: args}, false)
			if o.code != 1 {
				continue
			}
			// Apply the diff the old build made with both builds.
			fd := c.write(fmt.Sprintf("%v-%v-%v.diff", id, i, format), o.stdout)
			args = append(append([]string{}, base...), options...)
			c.both(run{args: append(args, "-f", format, "-p", fd, fa)}, false)
			// And to the other document, which often fails.
			c.both(run{args: append(args, "-f", format, "-p", fd, fb)}, false)
			// Translate it.
			for _, translation := range []string{"jd2patch", "jd2merge", "patch2jd", "merge2jd"} {
				if strings.HasPrefix(translation, format) {
					c.both(run{args: []string{"-t", translation, fd}}, false)
				}
			}
		}
	}
	// Reading from standard input.
	c.both(run{args: append(append([]string{}, base...), fa), stdin: b}, false)
	// Output to a file.
	out := id + "-out"
	c.both(run{args: append(append([]string{}, base...), "-o", out, fa, fb)}, false)
}

func (c *checker) document(id, doc string, yaml bool) {
	if yaml {
		f := c.write(id+".yaml", doc)
		c.both(run{args: []string{"-t", "yaml2json", f}}, false)
		c.both(run{args: []string{"-yaml", f, f}}, false)
	} else {
		f := c.write(id+".json", doc)
		c.both(run{args: []string{"-t", "json2yaml", f}}, false)
		c.both(run{args: []string{"-t", "yaml2json", f}}, false)
		c.both(run{args: []string{f, f}}, false)
	}
}

func main() {
	flag.Parse()
	if *oldBinary == "" || *newBinary == "" {
		flag.Usage()
		os.Exit(2)
	}
	for _, b := range []*string{oldBinary, newBinary} {
		abs, err := filepath.Abs(*b)
		if err != nil {
			panic(err)
		}
		*b = abs
	}
	dir, err := os.MkdirTemp("", "jd-compat")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	c := &checker{dir: dir, sem: make(chan struct{}, 8), unstable: map[string]int{}}

	// JSON documents: the spec cases, edge cases and generated documents.
	docs := append([]string{}, handwrittenJSON...)
	docs = append(docs, specDocuments(*specDir)...)
	r := rand.New(rand.NewSource(*seed))
	type pair struct{ a, b string }
	pairs := []pair{}
	for i := 0; i+1 < len(docs); i++ {
		pairs = append(pairs, pair{docs[i], docs[i+1]})
	}
	for i := 0; i < *random; i++ {
		v := generate(r, 0)
		a := marshal(v)
		docs = append(docs, a)
		// A changed copy gives a small diff. An unrelated one a large diff.
		pairs = append(pairs, pair{a, marshal(mutate(r, v, 0))})
		pairs = append(pairs, pair{a, marshal(mutate(r, mutate(r, v, 0), 0))})
		if i%5 == 0 {
			pairs = append(pairs, pair{a, marshal(generate(r, 0))})
		}
	}
	for i, d := range docs {
		c.async(func() { c.document(fmt.Sprintf("doc-%v", i), d, false) })
	}
	for i, p := range pairs {
		c.async(func() { c.pair(fmt.Sprintf("json-%v", i), p.a, p.b, false) })
		// The same documents as YAML, written by the old build.
		c.async(func() {
			id := fmt.Sprintf("yaml-%v", i)
			fa := c.write(id+"-src-a.json", p.a)
			fb := c.write(id+"-src-b.json", p.b)
			ya := execute(*oldBinary, c.dir, run{args: []string{"-t", "json2yaml", fa}})
			yb := execute(*oldBinary, c.dir, run{args: []string{"-t", "json2yaml", fb}})
			if ya.code != 0 || yb.code != 0 {
				return
			}
			c.pair(id, ya.stdout, yb.stdout, true)
		})
	}
	// YAML documents which use what JSON does not have.
	for i, d := range handwrittenYAML {
		c.async(func() { c.document(fmt.Sprintf("ydoc-%v", i), d, true) })
		next := handwrittenYAML[(i+1)%len(handwrittenYAML)]
		c.async(func() { c.pair(fmt.Sprintf("ypair-%v", i), d, next, true) })
	}
	// Diffs, valid and malformed, read and applied.
	for i, d := range diffs {
		c.async(func() {
			f := c.write(fmt.Sprintf("diff-%v.diff", i), d.diff)
			target := c.write(fmt.Sprintf("diff-%v.json", i), d.doc)
			c.both(run{args: []string{"-p", f, target}}, d.newSyntax)
			c.both(run{args: []string{"-yaml", "-p", f, target}}, d.newSyntax)
			c.both(run{args: []string{"-t", "jd2patch", f}}, d.newSyntax)
			c.both(run{args: []string{"-t", "jd2merge", f}}, d.newSyntax)
			c.both(run{args: []string{"-f", "patch", "-p", f, target}}, false)
			c.both(run{args: []string{"-f", "merge", "-p", f, target}}, false)
			c.both(run{args: []string{"-t", "patch2jd", f}}, false)
			c.both(run{args: []string{"-t", "merge2jd", f}}, false)
		})
	}
	c.wg.Wait()

	fmt.Printf("%v runs identical\n", c.same)
	fmt.Printf("%v runs differ as expected (the old build rejects the input)\n", c.expected)
	total := 0
	signatures := []string{}
	for s, n := range c.unstable {
		total += n
		signatures = append(signatures, s)
	}
	sort.Strings(signatures)
	fmt.Printf("%v runs where a build does not agree with itself but the builds agree with each other\n", total)
	for _, s := range signatures {
		fmt.Printf("  %v: jd %v\n", c.unstable[s], s)
	}
	sort.Strings(c.unexpected)
	for _, u := range c.unexpected {
		fmt.Println("UNEXPECTED " + u)
	}
	fmt.Printf("%v runs differ unexpectedly\n", len(c.unexpected))
	if len(c.unexpected) > 0 {
		os.RemoveAll(dir)
		os.Exit(1)
	}
}

func specDocuments(dir string) []string {
	docs := []string{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		var cases []struct {
			A string `json:"content_a"`
			B string `json:"content_b"`
		}
		if err := json.Unmarshal(b, &cases); err != nil {
			panic(err)
		}
		for _, c := range cases {
			docs = append(docs, c.A, c.B)
		}
	}
	return docs
}

func marshal(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

var keys = []string{"a", "b", "id", "name", "items", "", "0", "1", "100001", "-1", "1.5", "true", "null", "on", "~", "key with space", "ü", "a/b", "a~b", "2026-04-05", "<&>", "-"}
var words = []string{"", "foo", "bar", "baz", "x", "true", "null", "1", "100001", "2026-04-05", "line\nbreak", "tab\t", "quote\"", "ünïcode", "<&>", "~", "- a", "a: b", "#c", " lead"}

func generate(r *rand.Rand, depth int) interface{} {
	n := r.Intn(10)
	if depth > 3 {
		n = r.Intn(6)
	}
	switch n {
	case 0:
		return nil
	case 1:
		return r.Intn(2) == 0
	case 2:
		return float64(r.Intn(20) - 5)
	case 3:
		return []float64{0.1, 1.5, -2.25, 1e10, 1e-7, 3.14159, 100001, 0.011, 0.5}[r.Intn(9)]
	case 4, 5:
		return words[r.Intn(len(words))]
	case 6, 7:
		a := []interface{}{}
		for i := r.Intn(5); i > 0; i-- {
			a = append(a, generate(r, depth+1))
		}
		return a
	default:
		o := map[string]interface{}{}
		for i := r.Intn(5); i > 0; i-- {
			o[keys[r.Intn(len(keys))]] = generate(r, depth+1)
		}
		return o
	}
}

// mutate returns a changed deep copy.
func mutate(r *rand.Rand, v interface{}, depth int) interface{} {
	switch v := v.(type) {
	case []interface{}:
		a := []interface{}{}
		for _, e := range v {
			switch r.Intn(8) {
			case 0: // remove
			case 1:
				a = append(a, mutate(r, e, depth+1))
			case 2:
				a = append(a, generate(r, depth+1), e)
			default:
				a = append(a, e)
			}
		}
		if r.Intn(4) == 0 {
			a = append(a, generate(r, depth+1))
		}
		if r.Intn(8) == 0 {
			r.Shuffle(len(a), func(i, j int) { a[i], a[j] = a[j], a[i] })
		}
		return a
	case map[string]interface{}:
		o := map[string]interface{}{}
		names := []string{}
		for k := range v {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			switch r.Intn(6) {
			case 0: // remove
			case 1:
				o[k] = mutate(r, v[k], depth+1)
			default:
				o[k] = v[k]
			}
		}
		if r.Intn(3) == 0 {
			o[keys[r.Intn(len(keys))]] = generate(r, depth+1)
		}
		return o
	default:
		if r.Intn(2) == 0 {
			return generate(r, depth+1)
		}
		return v
	}
}

var handwrittenJSON = []string{
	``,
	` `,
	`null`,
	`true`,
	`0`,
	`-0`,
	`1.0`,
	`1e2`,
	`12345678901234567890`,
	`0.1234567890123456789`,
	`""`,
	`"a"`,
	`[]`,
	`{}`,
	`[[]]`,
	`[{}]`,
	`{"a":{}}`,
	`{"a":[]}`,
	`{"a":1,"a":2}`,
	`{"100001":{"name":"hello"}}`,
	`{"100001":{"name":"world"},"100002":{}}`,
	`{"0":"a","1":"b"}`,
	`["a","b"]`,
	`{"a":[1,2,3,4,5,6,7,8,9,10,11,12]}`,
	`{"a":[1,2,3,4,5,60,7,8,9,10,11,12,13]}`,
	`{"a":[{"id":1,"v":"x"},{"id":2,"v":"y"}]}`,
	`{"a":[{"id":2,"v":"z"},{"id":1,"v":"x"}]}`,
	`{"items":[{"id":"a","name":"n","x":[1,2]},{"id":"b","name":"m"}]}`,
	`{"items":[{"id":"b","name":"m","y":null},{"id":"a","name":"n","x":[2,1]}]}`,
	`[1,1,2,3]`,
	`[3,2,1,1,1]`,
	`{"a":1.001,"b":1.5}`,
	`{"a":1.002,"b":1.56}`,
	`{"a":"the quick brown fox"}`,
	`{"a":"the quick red fox"}`,
	`{"a":"<html>&amp;</html>","b":"\u2028\u0000"}`,
	`{"a":null}`,
	`{"a":{"b":{"c":{"d":[{"e":1}]}}}}`,
	`{"a":{"b":{"c":{"d":[{"e":2}]}}}}`,
	`{"-":1,"a/b":2,"a~b":3,"":4}`,
	`{"-":2,"a/b":3,"a~b":4,"":5}`,
	// Not JSON.
	`{`,
	`{"a":}`,
	`{1:2}`,
	`{a:1}`,
	`[1,]`,
	`{"a":1} x`,
	`'a'`,
	`!!timestamp "2026-04-05T00:00:00Z"`,
	`NaN`,
	"a: 1\nb: 2\n",
}

var handwrittenYAML = []string{
	"a: 1\nb: [1, 2]\n",
	"a: 1\nb: [1, 3]\nc: ~\n",
	"on:\n  push:\n    branches: [main]\n",
	"on: off\nyes: no\ny: n\n",
	"\"100001\":\n  name: hello\n",
	"\"100001\":\n  name: world\n'1': x\n",
	"base: &b {x: 1, y: [1, 2]}\nd:\n  <<: *b\n  y: 2\ne: *b\n",
	"base: &b {x: 1}\nd:\n  <<: [*b, {z: 3}]\n",
	"a: 1\n---\nb: 2\n",
	"--- !!set\n? a\n? b\n",
	"# just a comment\n",
	"---\n",
	"- a\n- b\n",
	"text: |\n  line one\n  line two\nfolded: >\n  folded\n  text\n",
	"a: 1.0\nb: 1e3\nc: 0x10\nd: \"2026-04-05\"\ne: \"1\"\nf: ~\ng: 0o17\nh: 1_000\ni: +1\n",
	"a: !!str 1\nb: !!int \"2\"\nc: !!float 3\nd: !!binary aGVsbG8=\n",
	"a: {b: {c: [1, {d: e}]}}\n",
	"a: {b: {c: [1, {d: f}, 2]}}\n",
	"? a\n: 1\n",
	"a: 12345678901234567890\n",
	"a: .inf\n",
	"a: .nan\n",
	"k: v\nk: w\n",
	"a: [1, 2\n",
	"\ta: 1\n",
	"a: *missing\n",
	"a: &a [*a]\n",
	"just a string\n",
	"null\n",
	"42\n",
	"\"quoted\"\n",
	"[]\n",
	"{}\n",
	// The old build rejects everything below.
	"100001:\n  name: hello\n",
	"100001:\n  name: world\n100002: {}\n",
	"true: 1\nfalse: 2\n",
	"null: 1\n",
	"~: 1\n",
	"1.5: a\n",
	"2026-04-05: a\n",
	"a: 2026-04-05\n",
	"a: 2001-12-14t21:59:43.10-05:00\n",
	"a:\n  - 1: x\n    b: y\n",
	"1: a\n\"1\": b\n",
	"1: a\n1.0: b\n",
	"0x10: a\n16: b\n",
	".nan: a\n",
	"? [a, b]\n: c\n",
	"? {a: b}\n: c\n",
}

type diffCase struct {
	diff string
	doc  string
	// newSyntax is true if the diff uses syntax which the old build
	// rejects and the new build defines.
	newSyntax bool
}

var diffs = []diffCase{
	{diff: "@ [\"a\"]\n- 1\n+ 2\n", doc: `{"a":1}`},
	{diff: "@ [\"a\"]\n- 1\n+ 2\n", doc: `{"a":3}`},
	{diff: "@ [\"a\"]\n- 1\n+ 2\n", doc: `[1]`},
	{diff: "@ [\"a\",\"b\"]\n+ 2\n", doc: `{}`},
	{diff: "@ [\"a\",0]\n+ 2\n", doc: `{}`},
	{diff: "@ [0]\n- 1\n", doc: `{"0":1}`},
	{diff: "@ [\"0\"]\n- 1\n", doc: `[1]`},
	{diff: "@ [\"a\",{}]\n- 1\n+ 2\n", doc: `{"a":[1,3]}`},
	{diff: "@ [\"a\",[]]\n- 1\n- 1\n+ 2\n", doc: `{"a":[1,1,3]}`},
	{diff: "@ [\"a\",{\"id\":1},\"v\"]\n- \"x\"\n+ \"y\"\n", doc: `{"a":[{"id":1,"v":"x"}]}`},
	{diff: "@ [\"a\",{\"id\":2},\"v\"]\n- \"x\"\n+ \"y\"\n", doc: `{"a":[{"id":1,"v":"x"}]}`},
	{diff: "@ [\"a\",[{\"id\":1}],\"v\"]\n- \"x\"\n+ \"y\"\n", doc: `{"a":[{"id":1,"v":"x"}]}`},
	{diff: "@ [\"a\",1]\n  1\n- 2\n+ 3\n]\n", doc: `{"a":[1,2]}`},
	{diff: "@ [\"a\",1]\n  9\n- 2\n+ 3\n]\n", doc: `{"a":[1,2]}`},
	{diff: "@ [\"a\",-1]\n+ 3\n", doc: `{"a":[1,2]}`},
	{diff: "^ {\"Merge\":true}\n@ [\"a\",\"b\"]\n+ 1\n", doc: `{}`},
	{diff: "^ {\"Merge\":true}\n@ [\"a\"]\n+\n", doc: `{"a":1}`},
	{diff: "^ \"SET\"\n@ [\"a\",{}]\n+ 1\n", doc: `{"a":[]}`},
	{diff: "^ {\"unknown\":1}\n@ [\"a\"]\n- 1\n", doc: `{"a":1}`},
	{diff: "@ []\n- {\"a\":1}\n+ [1,{\"b\":null}]\n", doc: `{"a":1}`},
	{diff: "", doc: `{"a":1}`},
	{diff: "\n\n", doc: `{"a":1}`},
	// JSON Patch and JSON Merge Patch.
	{diff: `[{"op":"test","path":"/a","value":1},{"op":"remove","path":"/a","value":1},{"op":"add","path":"/a","value":2}]`, doc: `{"a":1}`},
	{diff: `[{"op":"add","path":"/a/0","value":2}]`, doc: `{"a":[1]}`},
	{diff: `[{"op":"add","path":"/a/-","value":2}]`, doc: `{"a":[1]}`},
	{diff: `[{"op":"replace","path":"/a","value":2}]`, doc: `{"a":1}`},
	{diff: `{"a":{"b":null,"c":[1]}}`, doc: `{"a":{"b":1}}`},
	{diff: `{}`, doc: `{"a":1}`},
	{diff: `[]`, doc: `{"a":1}`},
	// Malformed.
	{diff: "@ [\"a\"]\n", doc: `{"a":1}`},
	{diff: "@ \"a\"\n- 1\n", doc: `{"a":1}`},
	{diff: "@ [\"a\"\n- 1\n", doc: `{"a":1}`},
	{diff: "@ [\"a\"]\n- {a:1}\n", doc: `{"a":1}`},
	{diff: "@ [\"a\"]\n- foo\n", doc: `{"a":1}`},
	{diff: "@ [\"a\"]\n- 1 2\n", doc: `{"a":1}`},
	{diff: "@ [\"a\"]\n+ 'x'\n", doc: `{"a":1}`},
	{diff: "@ [\"a\"]\n+ {\"b\":}\n", doc: `{"a":1}`},
	{diff: "@ [\"a\"]\n  1\n", doc: `{"a":1}`},
	{diff: "- 1\n", doc: `{"a":1}`},
	{diff: "x\n", doc: `{"a":1}`},
	{diff: "^ [\n@ [\"a\"]\n- 1\n", doc: `{"a":1}`},
	{diff: "@ [true]\n- 1\n", doc: `{"a":1}`},
	{diff: "@ [null]\n- 1\n", doc: `{"a":1}`},
	{diff: "@ [[\"a\"]]\n- 1\n", doc: `{"a":1}`},
	{diff: "@ [[1,2]]\n- 1\n", doc: `{"a":1}`},
	{diff: "@ [[[1]]]\n- 1\n", doc: `{"a":1}`},
	{diff: "@ [[{}]]\n- 1\n", doc: `[1]`},
	{diff: "@ [{\"a\":1},\"b\"]\n- 1\n", doc: `[{"a":1,"b":1}]`},
	{diff: "@ []\n- 1\n- 2\n", doc: `1`},
	{diff: "@ [\"a\"]\n- 1\n- 2\n", doc: `{"a":1}`},
	{diff: "@ [1e999]\n- 1\n", doc: `[1]`},
	{diff: "@ [{1:2}]\n- 1\n", doc: `[1]`},
	{diff: "@ [!!timestamp \"x\"]\n- 1\n", doc: `[1]`},
	{diff: "@ [\"a\"]\n+ 1e1000\n", doc: `{}`},
	{diff: "@ [\"a\"]\n+ {\"b\":1e1000}\n", doc: `{}`},
	{diff: "@ [[1e1000]]\n+ 1\n", doc: `{}`},
	{diff: "@ [\"a\"]\n+ {\"b\":1,\"b\":2}\n", doc: `{}`},
	// The syntax added for keys which are not strings and for
	// timestamps. The old build rejects all of these.
	{diff: "@ [[1]]\n- 1\n", doc: `{"1":1}`, newSyntax: true},
	{diff: "@ [[1]]\n+ 1\n", doc: `{}`, newSyntax: true},
	{diff: "@ [\"a\",[true]]\n+ 1\n", doc: `{"a":{}}`, newSyntax: true},
	{diff: "@ [[null]]\n+ 1\n", doc: `{}`, newSyntax: true},
	{diff: "@ [[1.5],\"b\"]\n+ 1\n", doc: `{}`, newSyntax: true},
	{diff: "@ [[!!timestamp \"2026-04-05T00:00:00Z\"]]\n+ 1\n", doc: `{}`, newSyntax: true},
	{diff: "@ [\"a\"]\n+ {1:2}\n", doc: `{}`, newSyntax: true},
	{diff: "@ [\"a\"]\n- 1\n+ !!timestamp \"2026-04-05T00:00:00Z\"\n", doc: `{"a":1}`, newSyntax: true},
	{diff: "^ {\"Merge\":true}\n@ [[1],\"b\"]\n+ 1\n", doc: `{}`, newSyntax: true},
}
