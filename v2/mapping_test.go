package jd

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func readYaml(t *testing.T, s string) JsonNode {
	t.Helper()
	n, err := ReadYamlString(s)
	if err != nil {
		t.Fatalf("ReadYamlString(%q): %v", s, err)
	}
	return n
}

func lines(s ...string) string {
	return strings.Join(s, "\n") + "\n"
}

// TestYamlKeysDiffAndPatch reads two YAML documents, checks the diff,
// reads the diff back, applies it and checks the YAML which is written.
func TestYamlKeysDiffAndPatch(t *testing.T) {
	tests := []struct {
		name     string
		a        string
		b        string
		options  []Option
		wantDiff string
		// wantYaml is the YAML of a after patching. Empty means b.
		wantYaml string
	}{{
		name: "issue 130 integer key",
		a: lines(
			`projectinfo:`,
			`  projectSettingHashMap:`,
			`    100001:`,
			`      name: hello`,
			`      alert: true`,
			`      disturbSend: true`,
		),
		b: lines(
			`projectinfo:`,
			`  projectSettingHashMap:`,
			`    100001:`,
			`      name: world`,
			`      alert: true`,
			`      disturbSend: true`,
		),
		wantDiff: lines(
			`@ ["projectinfo","projectSettingHashMap",[100001],"name"]`,
			`- "hello"`,
			`+ "world"`,
		),
		wantYaml: lines(
			`projectinfo:`,
			`    projectSettingHashMap:`,
			`        100001:`,
			`            alert: true`,
			`            disturbSend: true`,
			`            name: world`,
		),
	}, {
		name: "issue 83 boolean key",
		a:    lines(`true: 1`, `false: 2`),
		b:    lines(`true: 1`, `false: 3`),
		wantDiff: lines(
			`@ [[false]]`,
			`- 2`,
			`+ 3`,
		),
		wantYaml: lines(`false: 3`, `true: 1`),
	}, {
		name: "null key",
		a:    lines(`null: 1`),
		b:    lines(`~: 2`),
		wantDiff: lines(
			`@ [[null]]`,
			`- 1`,
			`+ 2`,
		),
		wantYaml: lines(`null: 2`),
	}, {
		name: "float key",
		a:    lines(`1.5: a`),
		b:    lines(`1.5: b`),
		wantDiff: lines(
			`@ [[1.5]]`,
			`- "a"`,
			`+ "b"`,
		),
		wantYaml: lines(`1.5: b`),
	}, {
		name: "timestamp key",
		a:    lines(`2001-12-14t21:59:43.10-05:00: a`),
		b:    lines(`2001-12-14t21:59:43.10-05:00: b`),
		wantDiff: lines(
			`@ [[!!timestamp "2001-12-14T21:59:43.1-05:00"]]`,
			`- "a"`,
			`+ "b"`,
		),
		wantYaml: lines(`2001-12-14T21:59:43.1-05:00: b`),
	}, {
		name: "date key",
		a:    lines(`2026-04-05: a`),
		b:    lines(`2026-04-05: b`),
		wantDiff: lines(
			`@ [[!!timestamp "2026-04-05T00:00:00Z"]]`,
			`- "a"`,
			`+ "b"`,
		),
		wantYaml: lines(`2026-04-05T00:00:00Z: b`),
	}, {
		name: "timestamp value",
		a:    lines(`when: 2026-04-05`),
		b:    lines(`when: 2026-04-06`),
		wantDiff: lines(
			`@ ["when"]`,
			`- !!timestamp "2026-04-05T00:00:00Z"`,
			`+ !!timestamp "2026-04-06T00:00:00Z"`,
		),
		wantYaml: lines(`when: 2026-04-06T00:00:00Z`),
	}, {
		name: "integer key is exact beyond 2^53",
		a:    lines(`9007199254740993: a`, `18446744073709551615: c`),
		b:    lines(`9007199254740993: b`, `18446744073709551615: c`),
		wantDiff: lines(
			`@ [[9007199254740993]]`,
			`- "a"`,
			`+ "b"`,
		),
		wantYaml: lines(`9007199254740993: b`, `18446744073709551615: c`),
	}, {
		name: "integer forms are one number",
		a:    lines(`0x10: a`, `0o10: b`, `1_000: c`, `2e3: d`, `-0: e`),
		b:    lines(`16: a`, `8: b`, `1000: c`, `2000.0: d`, `0: e`),
	}, {
		name: "add and remove keys of every type",
		a:    lines(`a: 1`, `1: one`, `true: yes`),
		b:    lines(`a: 1`, `2: two`, `null: nothing`, `1.5: half`, `2026-04-05: date`),
		wantDiff: lines(
			`@ [[null]]`,
			`+ "nothing"`,
			`@ [[true]]`,
			`- "yes"`,
			`@ [[1]]`,
			`- "one"`,
			`@ [[1.5]]`,
			`+ "half"`,
			`@ [[2]]`,
			`+ "two"`,
			`@ [[!!timestamp "2026-04-05T00:00:00Z"]]`,
			`+ "date"`,
		),
		wantYaml: lines(
			`null: nothing`,
			`1.5: half`,
			`2: two`,
			`a: 1`,
			`2026-04-05T00:00:00Z: date`,
		),
	}, {
		name: "number keys sort by value",
		a:    lines(`{}`),
		b:    lines(`10: a`, `9: b`, `-1: c`, `9.5: d`),
		wantDiff: lines(
			`@ [[-1]]`,
			`+ "c"`,
			`@ [[9]]`,
			`+ "b"`,
			`@ [[9.5]]`,
			`+ "d"`,
			`@ [[10]]`,
			`+ "a"`,
		),
		wantYaml: lines(`-1: c`, `9: b`, `9.5: d`, `10: a`),
	}, {
		name: "values with non-string keys use the value notation",
		a:    lines(`a: {}`),
		b:    lines(`a: {}`, `b:`, `  1: {true: [x, {null: 2026-04-05}]}`, `  s: t`),
		wantDiff: lines(
			`@ ["b"]`,
			`+ {1:{true:["x",{null:!!timestamp "2026-04-05T00:00:00Z"}]},"s":"t"}`,
		),
	}, {
		name: "the last non-string key is removed",
		a:    lines(`a: 1`, `2: b`),
		b:    lines(`a: 1`),
		wantDiff: lines(
			`@ [[2]]`,
			`- "b"`,
		),
		wantYaml: lines(`a: 1`),
	}, {
		name: "the first non-string key is added",
		a:    lines(`a: 1`),
		b:    lines(`a: 1`, `2: b`),
		wantDiff: lines(
			`@ [[2]]`,
			`+ "b"`,
		),
	}, {
		name: "an integer key and a string key with the same digits are different keys",
		a:    lines(`m: {1: a}`),
		b:    lines(`m: {"1": a}`),
		wantDiff: lines(
			`@ ["m",[1]]`,
			`- "a"`,
			`@ ["m","1"]`,
			`+ "a"`,
		),
	}, {
		name: "mapping replaced by another type",
		a:    lines(`m: {1: a}`),
		b:    lines(`m: [1, a]`),
		wantDiff: lines(
			`@ ["m"]`,
			`- {1:"a"}`,
			`+ [1,"a"]`,
		),
	}, {
		name: "another type replaced by a mapping",
		a:    lines(`m: text`),
		b:    lines(`m: {1: a}`),
		wantDiff: lines(
			`@ ["m"]`,
			`- "text"`,
			`+ {1:"a"}`,
		),
	}, {
		name: "mapping in a list",
		a:    lines(`- {1: a}`, `- {2: b}`),
		b:    lines(`- {1: a}`, `- {2: c}`),
		wantDiff: lines(
			`@ [1,[2]]`,
			`- "b"`,
			`+ "c"`,
		),
	}, {
		name: "mapping added to a list",
		a:    lines(`- {1: a}`),
		b:    lines(`- {1: a}`, `- {2: b}`),
		wantDiff: lines(
			`@ [1]`,
			`  {1:"a"}`,
			`+ {2:"b"}`,
			`]`,
		),
	}, {
		name:    "mapping in a set",
		a:       lines(`- {1: a}`, `- {2: b}`),
		b:       lines(`- {2: b}`, `- {3: c}`),
		options: []Option{SET},
		wantDiff: lines(
			`^ "SET"`,
			`@ [{}]`,
			`- {1:"a"}`,
			`+ {3:"c"}`,
		),
	}, {
		name:    "mapping in a multiset",
		a:       lines(`- {1: a}`, `- {1: a}`),
		b:       lines(`- {1: a}`, `- {3: c}`),
		options: []Option{MULTISET},
		wantDiff: lines(
			`^ "MULTISET"`,
			`@ [[]]`,
			`- {1:"a"}`,
			`+ {3:"c"}`,
		),
	}, {
		name:    "mapping in a set identified by a key",
		a:       lines(`- {id: x, 1: a}`, `- {id: y, 1: a}`),
		b:       lines(`- {id: x, 1: b, 2: c}`, `- {id: y, 1: a}`),
		options: []Option{SetKeys("id")},
		wantDiff: lines(
			`^ {"keys":["id"]}`,
			`@ [{"id":"x"},[1]]`,
			`- "a"`,
			`+ "b"`,
			`@ [{"id":"x"},[2]]`,
			`+ "c"`,
		),
	}, {
		name:    "object in a set gains its first non-string key",
		a:       lines(`- {id: x}`),
		b:       lines(`- {id: x, 1: b}`),
		options: []Option{SetKeys("id")},
		wantDiff: lines(
			`^ {"keys":["id"]}`,
			`@ [{"id":"x"},[1]]`,
			`+ "b"`,
		),
	}, {
		name:    "mapping in a set without the set key is identified by content",
		a:       lines(`- {1: a}`, `- {id: y}`),
		b:       lines(`- {1: b}`, `- {id: y}`),
		options: []Option{SetKeys("id")},
		wantDiff: lines(
			`^ {"keys":["id"]}`,
			`@ [{}]`,
			`- {1:"a"}`,
			`+ {1:"b"}`,
		),
	}, {
		name:    "path option with a non-string key",
		a:       lines(`1: {a: 1, b: 2}`, `2: {a: 1}`),
		b:       lines(`1: {a: 2, b: 3}`, `2: {a: 2}`),
		options: []Option{PathOption(Path{PathScalarKey{key: mappingKey{kind: keyNumber, text: "1"}}, PathKey("a")}, DIFF_OFF)},
		wantDiff: lines(
			`^ {"@":[[1],"a"],"^":["DIFF_OFF"]}`,
			`@ [[1],"b"]`,
			`- 2`,
			`+ 3`,
		),
		// As with string keys, the option also turns off ["a"] under
		// the sibling key 2.
		wantYaml: lines(`1:`, `    a: 1`, `    b: 3`, `2:`, `    a: 1`),
	}, {
		name:     "diffing turned off for keys which are added, removed and replaced",
		a:        lines(`1: a`, `2: b`, `4: [x]`),
		b:        lines(`2: c`, `3: d`, `4: [y]`),
		options:  []Option{DIFF_OFF},
		wantDiff: "",
		wantYaml: lines(`1: a`, `2: b`, `4:`, `    - x`),
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := readYaml(t, tt.a)
			b := readYaml(t, tt.b)
			diff := a.Diff(b, tt.options...)
			got := diff.Render(tt.options...)
			if got != tt.wantDiff {
				t.Errorf("diff:\n%v\nwant:\n%v", got, tt.wantDiff)
			}
			// The diff is read back from text and applied.
			read, err := ReadDiffString(got)
			if err != nil {
				t.Fatalf("ReadDiffString(%q): %v", got, err)
			}
			if again := stripOptions(read.Render()); again != stripOptions(got) {
				t.Errorf("diff read and rendered again:\n%v\nwant:\n%v", again, stripOptions(got))
			}
			patched, err := readYaml(t, tt.a).Patch(read)
			if err != nil {
				t.Fatalf("Patch: %v", err)
			}
			wantYaml := tt.wantYaml
			if wantYaml == "" {
				wantYaml = b.Yaml(tt.options...)
				if !patched.Equals(b, tt.options...) {
					t.Errorf("patched = %v. Want %v", patched.Json(), b.Json())
				}
				if d := readYaml(t, patched.Yaml(tt.options...)).Diff(b, tt.options...); len(d) != 0 {
					t.Errorf("patched differs from b: %v", d.Render())
				}
			}
			gotYaml := patched.Yaml(tt.options...)
			if tt.wantYaml == "" && len(tt.options) > 0 {
				// Sets and multisets are not written in a fixed order.
				wantYaml = gotYaml
			}
			if gotYaml != wantYaml {
				t.Errorf("patched yaml:\n%v\nwant:\n%v", gotYaml, wantYaml)
			}
			// The YAML which is written reads back as the same document.
			if !readYaml(t, gotYaml).Equals(patched, tt.options...) {
				t.Errorf("yaml %q does not read back as %v", gotYaml, patched.Json())
			}
		})
	}
}

// stripOptions removes the option lines of a diff.
func stripOptions(diff string) string {
	kept := []string{}
	for _, line := range strings.Split(diff, "\n") {
		if !strings.HasPrefix(line, "^ ") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// TestYamlArrayReplaced checks that an array which is removed whole is
// written in document order, as it is for JSON, so a patch finds it.
func TestYamlArrayReplaced(t *testing.T) {
	for _, options := range [][]Option{{}, {SET}, {MULTISET}} {
		a := readYaml(t, `[{3: c}, {1: a}, [{2: b}, x], z]`)
		b := readYaml(t, `{1: a}`)
		got := stripOptions(a.Diff(b, options...).Render(options...))
		want := lines(
			`@ []`,
			`- [{3:"c"},{1:"a"},[{2:"b"},"x"],"z"]`,
			`+ {1:"a"}`,
		)
		if got != want {
			t.Errorf("diff with %v:\n%v\nwant:\n%v", options, got, want)
		}
		read, err := ReadDiffString(a.Diff(b, options...).Render(options...))
		if err != nil {
			t.Fatal(err)
		}
		patched, err := a.Patch(read)
		if err != nil || !patched.Equals(b) {
			t.Errorf("patched with %v = %v %v", options, patched, err)
		}
	}
}

func TestYamlKeysMerge(t *testing.T) {
	a := readYaml(t, lines(`1: {a: b, c: d}`, `2: x`))
	b := readYaml(t, lines(`1: {a: e, c: d}`, `3: {4: y}`))
	diff := a.Diff(b, MERGE)
	want := lines(
		`^ {"Merge":true}`,
		`@ [[1],"a"]`,
		`+ "e"`,
		`^ {"Merge":true}`,
		`@ [[2]]`,
		`+`,
		`^ {"Merge":true}`,
		`@ [[3]]`,
		`+ {4:"y"}`,
	)
	if got := diff.Render(); got != want {
		t.Errorf("diff:\n%v\nwant:\n%v", got, want)
	}
	read, err := ReadDiffString(want)
	if err != nil {
		t.Fatal(err)
	}
	patched, err := a.Patch(read)
	if err != nil {
		t.Fatal(err)
	}
	if !patched.Equals(b) {
		t.Errorf("patched = %v. Want %v", patched.Json(), b.Json())
	}
	// A merge patch is a JSON document so it cannot hold these keys.
	_, err = diff.RenderMerge()
	if err == nil || !strings.Contains(err.Error(), "cannot render as JSON Merge Patch: mapping key 1 is not a string") {
		t.Errorf("RenderMerge error = %v", err)
	}
	// A merge creates the mappings and objects on the way to a value.
	for _, tt := range []struct {
		diff string
		want string
	}{
		{lines(`^ {"Merge":true}`, `@ [[1],"a",[2]]`, `+ "x"`), lines(`1:`, `    a:`, `        2: x`)},
		{lines(`^ {"Merge":true}`, `@ ["a",[1],"b"]`, `+ "x"`), lines(`a:`, `    1:`, `        b: x`)},
		{lines(`^ {"Merge":true}`, `@ [[1]]`, `+`), lines(`{}`)},
		{lines(`^ {"Merge":true}`, `@ [[1],[2]]`, `+`), lines(`1: {}`)},
	} {
		d, err := ReadDiffString(tt.diff)
		if err != nil {
			t.Fatal(err)
		}
		for _, start := range []JsonNode{voidNode{}, jsonObject{}, yamlMapping{}} {
			n, err := start.Patch(d)
			if err != nil {
				t.Fatal(err)
			}
			if got := n.Yaml(); got != tt.want {
				t.Errorf("%T patched with %q = %q. Want %q", start, tt.diff, got, tt.want)
			}
		}
	}
	// A merge into a mapping follows an existing non-string key.
	d, _ := ReadDiffString(lines(`^ {"Merge":true}`, `@ [[1],[2]]`, `+ "x"`))
	n, err := readYaml(t, `1: {3: y}`).Patch(d)
	if err != nil || n.Yaml() != lines(`1:`, `    2: x`, `    3: "y"`) {
		t.Errorf("got %q %v", n.Yaml(), err)
	}
	// A merge replaces a whole mapping.
	d, _ = ReadDiffString(lines(`^ {"Merge":true}`, `@ []`, `+ "x"`))
	n, err = readYaml(t, `1: a`).Patch(d)
	if err != nil || n.Json() != `"x"` {
		t.Errorf("got %v %v", n, err)
	}
	// A mapping diffs against another type at the root.
	if got := readYaml(t, `1: a`).Diff(jsonString("x")).Render(); got != lines(`@ []`, `- {1:"a"}`, `+ "x"`) {
		t.Errorf("got %v", got)
	}
	if got := (jsonObject{}).Diff(readYaml(t, `1: a`)).Render(); got != lines(`@ [[1]]`, `+ "a"`) {
		t.Errorf("got %v", got)
	}
	// An error below a new mapping is returned.
	d, _ = ReadDiffString(lines(`^ {"Merge":true}`, `@ [[1],0]`, `+ "x"`))
	if _, err := (voidNode{}).Patch(d); err == nil {
		t.Errorf("expected error")
	}
}

func TestYamlKeysPatchErrors(t *testing.T) {
	tests := []struct {
		name string
		a    string
		diff string
		want string
	}{{
		name: "wrong value at a non-string key",
		a:    `1: a`,
		diff: lines(`@ [[1]]`, `- "b"`, `+ "c"`),
		want: `found "a" at [1]: expected "b"`,
	}, {
		name: "wrong mapping",
		a:    `1: a`,
		diff: lines(`@ []`, `- {1:"b"}`, `+ {1:"c"}`),
		want: `found {1:"a"} at []: expected {1:"b"}`,
	}, {
		name: "index into a mapping",
		a:    `1: a`,
		diff: lines(`@ [0]`, `- "a"`),
		want: `found {1:"a"} at []: expected JSON object`,
	}, {
		name: "multiple removals from a mapping",
		a:    `1: a`,
		diff: lines(`@ []`, `- {1:"a"}`, `- {1:"a"}`),
		want: `zero length path with multiple add or remove`,
	}, {
		name: "error below a non-string key",
		a:    `1: {2: a}`,
		diff: lines(`@ [[1],[2]]`, `- "b"`),
		want: `found "a" at [1 2]: expected "b"`,
	}, {
		name: "non-string key in an array",
		a:    `[a]`,
		diff: lines(`@ [[1]]`, `- "a"`),
		want: `invalid path element`,
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := ReadDiffString(tt.diff)
			if err == nil {
				_, err = readYaml(t, tt.a).Patch(d)
			}
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v. Want %v", err, tt.want)
			}
		})
	}
	// Multiple values cannot be built by reading a diff.
	m := readYaml(t, `1: a`)
	_, err := m.Patch(Diff{{Path: Path{}, Remove: []JsonNode{m, m}}})
	if err == nil || !strings.Contains(err.Error(), "multiple removals") {
		t.Errorf("error = %v", err)
	}
}

// TestYamlKeysNeverDropped checks that keys which are the same key are
// an error and never one pair silently replacing another.
func TestYamlKeysNeverDropped(t *testing.T) {
	for yaml, want := range map[string]string{
		"1: a\n1.0: b\n":                           `yaml: line 2: mapping key "1.0" is the same key as "1" at line 1`,
		"0x10: a\n16: b\n":                         `yaml: line 2: mapping key "16" is the same key as "0x10" at line 1`,
		"a:\n  - 1e3: a\n    1000: b\n":            `yaml: line 3: mapping key "1000" is the same key as "1e3" at line 2`,
		"2026-04-05: a\n2026-04-05T00:00:00Z: b\n": `yaml: line 2: mapping key "2026-04-05T00:00:00Z" is the same key as "2026-04-05" at line 1`,
		"x: &x 1\n*x : a\n1: b\n":                  `yaml: line 3: mapping key "1" is the same key as "1" at line 1`,
		".nan: a\n":                                `yaml: line 1: unsupported key: NaN is not a finite number`,
		"a: {.inf: a}\n":                           `yaml: line 1: unsupported key: +Inf is not a finite number`,
		"1: a\n\"1\": b\n":                         `mapping key "1" already defined at line 1`,
		"? [a, b]\n: c\n":                          `invalid map key`,
	} {
		_, err := ReadYamlString(yaml)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ReadYamlString(%q) error = %v. Want %v", yaml, err, want)
		}
	}
	// Values which were not supported before still are not.
	if _, err := ReadYamlString("1: 12345678901234567890\n"); err == nil || err.Error() != "unsupported type uint64" {
		t.Errorf("error = %v", err)
	}
	// Merge keys are not duplicates. The explicit key wins as in YAML.
	n := readYaml(t, "base: &b {1: a, 2: b}\nm:\n  <<: *b\n  1: c\n")
	if got := n.Json(); got != `{"base":{1:"a",2:"b"},"m":{1:"c",2:"b"}}` {
		t.Errorf("got %v", got)
	}
	// Native maps can hold what a YAML document cannot.
	zone1 := time.FixedZone("", 3601)
	zone2 := time.FixedZone("", 3601)
	for _, m := range []map[interface{}]interface{}{
		{1: "a", 1.0: "b"},
		{int64(1): "a", uint64(1): "b"},
		{json.Number("1"): "a", json.Number("1.0"): "b"},
		{time.Unix(0, 0).In(zone1): "a", time.Unix(0, 0).In(zone2): "b"},
		{math.NaN(): "a"},
		{math.Inf(-1): "a"},
		{json.Number("x"): "a"},
		{json.Number("1e999"): "a"},
		{"a": []interface{}{map[interface{}]interface{}{struct{}{}: 1}}},
		{1: struct{}{}},
	} {
		_, err := NewJsonNode(m)
		if err == nil {
			t.Errorf("NewJsonNode(%v) expected error", m)
		}
	}
}

func TestMappingKeys(t *testing.T) {
	tests := []struct {
		native   interface{}
		notation string
		value    interface{}
	}{
		{nil, `null`, nil},
		{true, `true`, true},
		{false, `false`, false},
		{1, `1`, int64(1)},
		{int64(-5), `-5`, int64(-5)},
		{uint64(math.MaxUint64), `18446744073709551615`, uint64(math.MaxUint64)},
		{1.0, `1`, int64(1)},
		{-9223372036854775808.0, `-9223372036854775808`, int64(math.MinInt64)},
		{9223372036854775808.0, `9223372036854775808`, uint64(1 << 63)},
		{1.5, `1.5`, 1.5},
		{1e300, `1e+300`, 1e300},
		{json.Number("1e3"), `1000`, int64(1000)},
		{json.Number("18446744073709551615"), `18446744073709551615`, uint64(math.MaxUint64)},
		{json.Number("0.25"), `0.25`, 0.25},
		{time.Date(2001, 12, 14, 21, 59, 43, 100000000, time.UTC), `!!timestamp "2001-12-14T21:59:43.1Z"`, time.Date(2001, 12, 14, 21, 59, 43, 100000000, time.UTC)},
	}
	for _, tt := range tests {
		k, err := newMappingKey(tt.native)
		if err != nil {
			t.Fatal(err)
		}
		if got := k.notation(); got != tt.notation {
			t.Errorf("newMappingKey(%v).notation() = %v. Want %v", tt.native, got, tt.notation)
		}
		pe := PathScalarKey{key: k}
		if got := pe.String(); got != tt.notation {
			t.Errorf("String() = %v. Want %v", got, tt.notation)
		}
		got := pe.Value()
		if gotTime, ok := got.(time.Time); ok {
			if !gotTime.Equal(tt.value.(time.Time)) {
				t.Errorf("Value() = %v. Want %v", got, tt.value)
			}
		} else if got != tt.value {
			t.Errorf("Value() = %#v. Want %#v", got, tt.value)
		}
		if _, ok := k.pathElement().(PathScalarKey); !ok {
			t.Errorf("pathElement() = %T", k.pathElement())
		}
		// The key survives a path written and read.
		p := Path{pe}
		read, err := readPath(p.render())
		if err != nil || len(read) != 1 || read[0] != pe {
			t.Errorf("readPath(%v) = %v %v. Want %v", p.render(), read, err, p)
		}
	}
	if pe := stringKey("a").pathElement(); pe != PathKey("a") {
		t.Errorf("got %v", pe)
	}
	if n := stringKey("a").node(); n != jsonString("a") {
		t.Errorf("got %v", n)
	}
	if v := stringKey("a").native(); v != "a" {
		t.Errorf("got %v", v)
	}
	// Order: null, booleans, numbers by value, strings, timestamps.
	keys := []mappingKey{}
	for _, native := range []interface{}{
		time.Unix(1, 0).UTC(), "b", "a", "10", 10, 9.5, -1, true, false, nil, time.Unix(0, 0).UTC(),
	} {
		k, _ := newMappingKey(native)
		keys = append(keys, k)
	}
	sortMappingKeys(keys)
	got := []string{}
	for _, k := range keys {
		got = append(got, k.notation())
	}
	want := `null false true -1 9.5 10 "10" "a" "b" !!timestamp "1970-01-01T00:00:00Z" !!timestamp "1970-01-01T00:00:01Z"`
	if strings.Join(got, " ") != want {
		t.Errorf("order = %v. Want %v", strings.Join(got, " "), want)
	}
}

// TestMappingMatchesObject checks that a mapping with only string keys
// is indistinguishable from an object: same equality, hash, identity,
// rendering, diff and patch. This is what keeps JSON behavior unchanged
// when the two types meet.
func TestMappingMatchesObject(t *testing.T) {
	optionSets := [][]Option{
		{},
		{SET},
		{MULTISET},
		{MERGE},
		{SetKeys("id")},
		{SetKeys("foo", "missing")},
		{Precision(0.5)},
		{DIFF_OFF},
		{PathOption(Path{PathKey("foo")}, DIFF_OFF)},
		{PathOption(Path{}, DIFF_OFF), PathOption(Path{PathKey("foo")}, DIFF_ON)},
	}
	objects := []JsonNode{}
	for _, s := range corpus {
		n, err := ReadJsonString(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := n.(jsonObject); ok {
			objects = append(objects, n)
		}
	}
	lift := func(n JsonNode) JsonNode {
		m, _ := asMapping(n)
		return m
	}
	clone := func(n JsonNode) JsonNode {
		c, err := ReadJsonString(n.Json())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, options := range optionSets {
		o := refine(newOptions(options), nil)
		for _, a := range objects {
			ma := lift(a)
			if ma.Json() != a.Json() || ma.Yaml() != a.Yaml() {
				t.Errorf("mapping renders %v. Want %v", ma.Json(), a.Json())
			}
			if ma.hashCode(o) != a.hashCode(o) {
				t.Errorf("hash of mapping %v differs", a.Json())
			}
			if ma.(mappingNode).ident(o) != a.(mappingNode).ident(o) {
				t.Errorf("ident of mapping %v differs with %v", a.Json(), options)
			}
			if !ma.Equals(a, options...) || !a.Equals(ma, options...) {
				t.Errorf("mapping %v not equal to itself as an object", a.Json())
			}
			for _, b := range objects {
				mb := lift(b)
				want := a.Diff(b, options...).Render()
				for name, d := range map[string]Diff{
					"mapping and mapping": ma.Diff(mb, options...),
					"mapping and object":  ma.Diff(b, options...),
					"object and mapping":  a.Diff(mb, options...),
				} {
					if got := d.Render(); got != want {
						t.Errorf("%v diff of %v and %v with %v:\n%v\nwant:\n%v", name, a.Json(), b.Json(), options, got, want)
					}
				}
				if a.Equals(b, options...) != ma.Equals(mb, options...) || a.Equals(b, options...) != a.Equals(mb, options...) {
					t.Errorf("equality of %v and %v differs for mappings", a.Json(), b.Json())
				}
				// Patch a mapping and an object with the same diff.
				diff := a.Diff(b, options...)
				patchedObject, errObject := clone(a).Patch(diff)
				patchedMapping, errMapping := lift(clone(a)).Patch(diff)
				if (errObject == nil) != (errMapping == nil) {
					t.Errorf("patch errors differ: %v and %v", errObject, errMapping)
				}
				if errObject == nil && patchedObject.Json() != patchedMapping.Json() {
					t.Errorf("patched mapping = %v. Want %v", patchedMapping.Json(), patchedObject.Json())
				}
			}
		}
	}
	// Other types are neither mappings nor equal to one.
	if _, ok := asMapping(jsonArray{}); ok {
		t.Errorf("an array is not a mapping")
	}
	if isMapping(jsonString("a")) || !isMapping(yamlMapping{}) || !isMapping(jsonObject{}) {
		t.Errorf("isMapping is wrong")
	}
	if (yamlMapping{}).Equals(jsonArray{}) || (jsonObject{}).Equals(jsonArray{}) {
		t.Errorf("a mapping is not equal to an array")
	}
	m := readYaml(t, `{1: a, b: c}`)
	if m.Equals(readYaml(t, `{1: a}`)) || m.Equals(readYaml(t, `{1: a, 2: c}`)) || m.Equals(readYaml(t, `{1: x, b: c}`)) {
		t.Errorf("mappings with different pairs are not equal")
	}
	if !m.Equals(readYaml(t, `{b: c, 1.0: a}`)) || m.hashCode(newOptions(nil)) != readYaml(t, `{b: c, 1.0: a}`).hashCode(newOptions(nil)) {
		t.Errorf("mappings with the same pairs are equal")
	}
	if m.hashCode(newOptions(nil)) == readYaml(t, `{"1": a, b: c}`).hashCode(newOptions(nil)) {
		t.Errorf("an integer key and a string key hash differently")
	}
	// A mapping passes through NewJsonNode.
	if n, err := NewJsonNode(m); err != nil || !n.Equals(m) {
		t.Errorf("NewJsonNode(mapping) = %v %v", n, err)
	}
}

func TestYamlOnlyValuesAndJson(t *testing.T) {
	for yaml, want := range map[string]string{
		`{1: a}`:                 `mapping key 1 is not a string and cannot be represented in JSON`,
		`{a: [{true: b}]}`:       `mapping key true is not a string and cannot be represented in JSON`,
		`[{null: b}]`:            `mapping key null is not a string and cannot be represented in JSON`,
		`2026-04-05`:             `timestamp 2026-04-05T00:00:00Z cannot be represented in JSON`,
		`{a: 2026-04-05}`:        `timestamp 2026-04-05T00:00:00Z cannot be represented in JSON`,
		`{2026-04-05: {b: c}}`:   `mapping key !!timestamp "2026-04-05T00:00:00Z" is not a string and cannot be represented in JSON`,
		`{a: {b: 1}, c: {1: 2}}`: `mapping key 1 is not a string and cannot be represented in JSON`,
	} {
		n := readYaml(t, yaml)
		// json.Marshal is the strict way to get JSON.
		_, err := json.Marshal(n)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("json.Marshal(%v) error = %v. Want %v", yaml, err, want)
		}
		// Json cannot fail so it renders the value notation.
		notation := n.Json()
		if json.Valid([]byte(notation)) {
			t.Errorf("Json() of %v is valid JSON: %v", yaml, notation)
		}
		read, err := readValue(notation)
		if err != nil || !read.Equals(n) {
			t.Errorf("readValue(%v) = %v %v. Want %v", notation, read, err, yaml)
		}
		// A JSON Patch cannot hold the value.
		_, err = Diff{{Path: Path{PathKey("a")}, Add: []JsonNode{n}}}.RenderPatch()
		if err == nil || !strings.Contains(err.Error(), "cannot render as JSON Patch: "+want) {
			t.Errorf("RenderPatch error = %v. Want %v", err, want)
		}
		// A JSON Merge Patch cannot hold the value.
		_, err = Diff{{Metadata: Metadata{Merge: true}, Path: Path{PathKey("a")}, Add: []JsonNode{n}}}.RenderMerge()
		if err == nil || !strings.Contains(err.Error(), "cannot render as JSON Merge Patch: "+want) {
			t.Errorf("RenderMerge error = %v. Want %v", err, want)
		}
	}
	// A JSON Pointer cannot hold the key.
	_, err := readYaml(t, `{1: a}`).Diff(readYaml(t, `{1: b}`)).RenderPatch()
	if err == nil || err.Error() != "JSON Pointer does not support object keys that are not strings: 1" {
		t.Errorf("RenderPatch error = %v", err)
	}
	// A value without anything YAML specific is JSON as before.
	n := readYaml(t, `{a: [{b: 1}]}`)
	b, err := json.Marshal(n)
	if err != nil || string(b) != `{"a":[{"b":1}]}` || n.Json() != string(b) {
		t.Errorf("json.Marshal = %v %v", string(b), err)
	}
	// A mapping which lost its non-string keys is JSON again.
	m := readYaml(t, `{1: a, b: c}`)
	d, _ := ReadDiffString(lines(`@ [[1]]`, `- "a"`))
	m, err = m.Patch(d)
	if err != nil {
		t.Fatal(err)
	}
	b, err = json.Marshal(m)
	if err != nil || string(b) != `{"b":"c"}` || m.Json() != string(b) {
		t.Errorf("json.Marshal = %v %v", string(b), err)
	}
	// Unsupported values still panic as before.
	defer func() {
		if recover() == nil {
			t.Errorf("expected panic")
		}
	}()
	readYaml(t, `{1: .inf}`).Json()
}

// TestYamlOfMapping checks that a document with a non-string key is
// written like any other: string keys in the same order and with the
// same quoting, at any depth.
func TestYamlOfMapping(t *testing.T) {
	a := lines(
		`"1": string one`,
		`"true": string true`,
		`a10: natural order`,
		`a2: natural order`,
		`b:`,
		`    - []`,
		`    - {}`,
		`    - - x`,
		`      - "null"`,
		`    - "on": 1`,
		`      "y": 2.5`,
		`      z: |-`,
		`        two`,
		`        lines`,
		`c: !!binary /w==`,
	)
	plain := readYaml(t, a)
	wantPlain := lines(
		`"1": string one`,
		`a2: natural order`,
		`a10: natural order`,
		`b:`,
		`    - []`,
		`    - {}`,
		`    - - x`,
		`      - "null"`,
		`    - "on": 1`,
		`      "y": 2.5`,
		`      z: |-`,
		`        two`,
		`        lines`,
		`c: !!binary /w==`,
		`"true": string true`,
	)
	if got := plain.Yaml(); got != wantPlain {
		t.Fatalf("yaml:\n%v\nwant:\n%v", got, wantPlain)
	}
	// The same document under a non-string key, and with one inside.
	nested := readYaml(t, "7:\n"+indent(a)+"    b2: {8: x}\n")
	want := "7:\n" + indent(wantPlain[:strings.Index(wantPlain, "c: ")]) + "    b2:\n        8: x\n" + indent(wantPlain[strings.Index(wantPlain, "c: "):])
	if got := nested.Yaml(); got != want {
		t.Errorf("yaml:\n%v\nwant:\n%v", got, want)
	}
	if !readYaml(t, nested.Yaml()).Equals(nested) {
		t.Errorf("yaml does not read back")
	}
	// Deep nesting is written in linear time.
	deep := strings.Repeat("{1: ", 2000) + "x" + strings.Repeat("}", 2000)
	n := readYaml(t, deep)
	if !readYaml(t, n.Yaml()).Equals(n) {
		t.Errorf("deep yaml does not read back")
	}
}

func indent(s string) string {
	out := ""
	for _, line := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
		out += "    " + line + "\n"
	}
	return out
}

func TestTimestamp(t *testing.T) {
	a := readYaml(t, `2001-12-14t21:59:43.10-05:00`)
	b := readYaml(t, `2001-12-14 21:59:43.10`)
	if a.Json() != `!!timestamp "2001-12-14T21:59:43.1-05:00"` {
		t.Errorf("got %v", a.Json())
	}
	if a.Yaml() != "2001-12-14T21:59:43.1-05:00\n" {
		t.Errorf("got %q", a.Yaml())
	}
	if !a.Equals(a) || a.Equals(b) || a.Equals(jsonString("2001-12-14T21:59:43.1-05:00")) {
		t.Errorf("timestamp equality is wrong")
	}
	o := newOptions(nil)
	if a.hashCode(o) == b.hashCode(o) || a.hashCode(o) == jsonString("2001-12-14T21:59:43.1-05:00").hashCode(o) {
		t.Errorf("timestamp hash is wrong")
	}
	d := a.Diff(b)
	want := lines(
		`@ []`,
		`- !!timestamp "2001-12-14T21:59:43.1-05:00"`,
		`+ !!timestamp "2001-12-14T21:59:43.1Z"`,
	)
	if d.Render() != want {
		t.Errorf("got %v", d.Render())
	}
	read, err := ReadDiffString(want)
	if err != nil {
		t.Fatal(err)
	}
	patched, err := a.Patch(read)
	if err != nil || !patched.Equals(b) {
		t.Errorf("patched = %v %v", patched, err)
	}
	// A timestamp passes through NewJsonNode.
	if n, err := NewJsonNode(a); err != nil || !n.Equals(a) {
		t.Errorf("NewJsonNode(timestamp) = %v %v", n, err)
	}
	// A quoted string is still a string.
	if s := readYaml(t, `"2001-12-14"`); s != jsonString("2001-12-14") {
		t.Errorf("got %v", s)
	}
}

func TestPathScalarKey(t *testing.T) {
	// A path is read with every digit of an integer key.
	p, err := readPath(`["a",[9007199254740993],0,[true],[null],[1.50],{},[],[{"id":1}],[-0]]`)
	if err != nil {
		t.Fatal(err)
	}
	want := `["a",[9007199254740993],0,[true],[null],[1.5],{},[],[{"id":1}],[0]]`
	if p.render() != want {
		t.Errorf("got %v. Want %v", p.render(), want)
	}
	if got := p.JsonNode().Json(); got != `["a",[9007199254740992],0,[true],[null],[1.5],{},[],[{"id":1}],[0]]` {
		t.Errorf("JsonNode = %v", got)
	}
	// NewPath reads the same elements from JSON.
	n, _ := ReadJsonString(`["a",[5],[false],[null]]`)
	p, err = NewPath(n)
	if err != nil {
		t.Fatal(err)
	}
	if p.render() != `["a",[5],[false],[null]]` {
		t.Errorf("got %v", p.render())
	}
	b, err := json.Marshal(p)
	if err != nil || string(b) != `["a",[5],[false],[null]]` {
		t.Errorf("json.Marshal(path) = %v %v", string(b), err)
	}
	// A timestamp key is not JSON.
	p, err = readPath(`[[!!timestamp "2026-04-05T00:00:00Z"],"a"]`)
	if err != nil {
		t.Fatal(err)
	}
	if p.render() != `[[!!timestamp "2026-04-05T00:00:00Z"],"a"]` {
		t.Errorf("got %v", p.render())
	}
	if _, err := json.Marshal(p); err == nil {
		t.Errorf("expected error")
	}
	if got := p.JsonNode().(jsonArray)[0].(jsonArray)[0]; got != yamlTimestamp("2026-04-05T00:00:00Z") {
		t.Errorf("got %v", got)
	}
	// Paths which were errors before are still errors with the same text.
	for path, want := range map[string]string{
		`[["a"]]`:             `multiset keys must be an object. got jd.jsonString`,
		`[[[1]]]`:             `multiset keys must be an object. got jd.jsonArray`,
		`[[1,2]]`:             `multiset path element must have length 0 or 1. got 2`,
		`[[1],[[]]]`:          `multiset keys must be an object. got jd.jsonArray`,
		`[[1],`:               `Invalid path. unexpected end of JSON input`,
		`[[!!timestamp "x"]]`: `Invalid path. invalid character '!' looking for beginning of value`,
		`[{1:2}]`:             `Invalid path. invalid character '1' looking for beginning of object key string`,
		`{1:2}`:               `Invalid path. invalid character '1' looking for beginning of object key string`,
		`1`:                   `path must be an array. got jd.jsonNumber`,
		``:                    `path must be an array. got jd.voidNode`,
	} {
		_, err := readPath(path)
		if err == nil || err.Error() != want {
			t.Errorf("readPath(%v) error = %v. Want %v", path, err, want)
		}
	}
}
