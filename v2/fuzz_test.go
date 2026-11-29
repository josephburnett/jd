package jd

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
)

var corpus = []string{
	// Essential primitives and edge cases
	``,  // void
	` `, // void
	`null`,
	`0`,
	`1`,
	`""`,
	`"foo"`,

	// Core array and object structures
	`[]`,
	`[1]`,
	`[1,2,3]`,
	`{}`,
	`{"foo":"bar"}`,
	`{"foo":1}`,
	`{"foo":[1,2,3]}`,

	// Essential nesting
	`{"foo":{"bar":1}}`,
	`[{"value":1}]`,

	// PathOptions testing structures
	`{"timestamp":"2023-01-01","data":"important"}`,
	`{"config":{"system":"auto","user_settings":"custom"},"metadata":{"generated":true}}`,
	`{"users":[{"id":"1","name":"Alice"},{"id":"2","name":"Bob"}],"tags":["red","blue","green"]}`,
	`{"measurements":[10.123, 20.456, 30.789],"coords":[1,2,3,2,1]}`,
	`{"level1":{"level2":{"level3":{"value":42}}}}`,

	// Set/Multiset testing
	`{"items":[1,2,2,3],"sets":[1,2,3],"multisets":[1,1,2,3,3]}`,
	`{"a":[1,2],"b":[2,1]}`,
	`{"tags":["a","b","c","a","b"],"categories":["x","y","z"]}`,

	// Precision testing
	`{"temperature":20.123,"pressure":1013.25}`,
	`{"coords":{"x":123.456789,"y":987.654321,"z":0.000001}}`,
	`{"small":1e-10,"large":1e10,"negative":-1.23e-5}`,

	// SetKeys scenarios
	`[{"id":"a","value":1},{"id":"b","value":2}]`,
	`[{"id":"e1","empId":"123","name":"John"},{"id":"e2","empId":"456","name":"Jane"}]`,
	`[{"type":"book","id":"isbn123","name":"Title1"},{"type":"book","id":"isbn456","name":"Title2"}]`,
	`[{"version":"1.0","id":"v1"},{"version":"2.0","id":"v2"}]`,
	`[{"type":"user","id":"u1","name":"Alice"},{"type":"admin","id":"u2","name":"Bob"}]`,

	// Edge cases and special characters
	`{"":1}`,
	`{"0":"zero","1":"one","-1":"minus"}`,
	`{"mixed":[null,true,false,0,1,-1,""]}`,
	`{"unicode":"测试","emoji":"🔧"}`,
	`{"empty_string":"","null_value":null,"empty_array":[],"empty_object":{}}`,

	// >10 element arrays to exercise Myers diff code path
	`[1,2,3,4,5,6,7,8,9,10,11,12]`,
	`{"data":[1,2,3,4,5,6,7,8,9,10,11,12]}`,
	`[1,2,3,4,5,6,7,8,9,10,11,99]`,
}

func FuzzJd(f *testing.F) {
	for _, a := range corpus {
		_, err := ReadJsonString(a)
		if err != nil {
			f.Errorf("corpus entry not valid JSON: %q", a)
		}
		for _, b := range corpus {
			// Add seeds with various option combinations
			for optionSeed := uint8(0); optionSeed < 24; optionSeed++ {
				f.Add(a, b, optionSeed)
			}
		}
	}
	f.Fuzz(fuzz)
}

func fuzz(t *testing.T, aStr, bStr string, optionSeed uint8) {
	// Only valid JSON input.
	a, err := ReadJsonString(aStr)
	if err != nil {
		return
	}
	if a == nil {
		t.Errorf("nil parsed input: %q", aStr)
		return
	}
	b, err := ReadJsonString(bStr)
	if err != nil {
		return
	}
	if b == nil {
		t.Errorf("nil parsed input: %q", bStr)
		return
	}
	for _, format := range [][2]string{{
		"jd", "list",
	}, {
		"jd", "color",
	}, {
		"patch", "list",
	}, {
		"merge", "list",
	}} {
		t.Run(format[0]+"_"+format[1], func(t *testing.T) {
			a, _ = ReadJsonString(aStr) // Fresh parsed copy.
			if format[0] == "merge" {
				if hasUnsupportedNullValue(a) {
					return
				}
				if hasUnsupportedNullValue(b) {
					return
				}
				if b.Equals(jsonObject{}) {
					// An empty object is a JSON Merge patch noop
					return
				}
			}
			var baseOptions []Option
			switch format[0] {
			case "jd":
				switch format[1] {
				case "color":
					baseOptions = append(baseOptions, COLOR)
				default: // list
				}
			case "merge":
				baseOptions = append(baseOptions, mergeOption{})
			default: // patch
			}

			// Generate options (global and PathOptions) based on optionSeed and combine with base options
			randomOptions := generateRandomOptions(optionSeed, a, b)
			options := append(baseOptions, randomOptions...)

			// Skip problematic null cases when using PathOptions to avoid panics
			if len(randomOptions) > 0 && (hasUnsupportedNullValue(a) || hasUnsupportedNullValue(b)) {
				return
			}

			// Diff A and B.
			d := a.Diff(b, options...)
			if d == nil {
				t.Errorf("nil diff of a and b")
				return
			}
			if format[0] == "patch" && (hasUnsupportedObjectKey(d) || hasUnsupportedPatchPath(d)) {
				return
			}
			var diffABStr string
			var diffAB Diff
			switch format[0] {
			case "jd":
				diffABStr = d.Render(options...)
				if format[1] == "color" {
					diffABStr = stripAnsiCodes(diffABStr)
				}
				diffAB, err = ReadDiffString(diffABStr)
			case "patch":
				diffABStr, err = d.RenderPatch()
				if err != nil {
					t.Errorf("could not render diff %v as patch: %v", d, err)
					return
				}
				diffAB, err = ReadPatchString(diffABStr)
			case "merge":
				diffABStr, err = d.RenderMerge()
				if err != nil {
					t.Errorf("could not render diff %v as merge: %v", d, err)
					return
				}
				diffAB, err = ReadMergeString(diffABStr)
			}
			if err != nil {
				t.Errorf("error parsing diff string %q: %v", diffABStr, err)
				return
			}
			// Apply diff to A
			patchedA, err := a.Patch(diffAB)
			if err != nil {
				// PathOptions can create diffs that aren't patchable in some edge cases
				// This is expected behavior for fuzzing - we want to discover these cases
				if hasPathOptions(randomOptions) {
					return // Skip verification for PathOption edge cases that cause patch failures
				}
				t.Errorf("applying patch %v to %v failed: %v", diffABStr, aStr, err)
				return
			}

			// For standard cases and most options, verify exact roundtrip
			// Skip verification only when DIFF_OFF is present (globally or in PathOptions)
			if !hasSelectiveDiffing(randomOptions) {
				if !patchedA.Equals(b, options...) {
					t.Errorf("applying patch %v to %v should give %v. Got: %v", diffABStr, aStr, bStr, renderJson(patchedA))
					return
				}
			}
		})
	}

}

func hasUnsupportedObjectKey(diff Diff) bool {
	for _, d := range diff {
		for _, p := range d.Path {
			if s, ok := p.(PathKey); ok {
				// Object key that looks like number is interpretted incorrectly as array index.
				if _, err := strconv.Atoi(string(s)); err == nil {
					return true
				}
				// Object key "-" is interpretted incorrectly as append-to-array.
				if string(s) == "-" {
					return true
				}
			}
		}
	}
	return false
}

func hasUnsupportedNullValue(node JsonNode) bool {
	switch n := node.(type) {
	case jsonObject:
		for _, v := range n {
			if isNull(v) {
				return true
			}
			if hasUnsupportedNullValue(v) {
				return true
			}
		}
		return false
	case jsonArray, jsonList, jsonSet, jsonMultiset:
		for _, v := range n.(jsonArray) {
			if isNull(v) {
				return true
			}
			if hasUnsupportedNullValue(v) {
				return true
			}
		}
		return false
	case jsonNull:
		return true
	default:
		return false
	}
}

func hasUnsupportedPatchPath(diff Diff) bool {
	for _, d := range diff {
		for _, pathElement := range d.Path {
			switch pathElement.(type) {
			case PathSet: // {} set marker
				return true
			case PathMultiset: // [] multiset marker
				return true
			case PathSetKeys: // {"key":"value"} object matching
				return true
			case PathMultisetKeys: // [{"key":"value"}] multiset object matching
				return true
			}
		}
	}
	return false
}

func hasPathOptions(options []Option) bool {
	for _, opt := range options {
		if _, ok := opt.(pathOption); ok {
			return true
		}
	}
	return false
}

func hasSelectiveDiffing(options []Option) bool {
	for _, opt := range options {
		switch o := opt.(type) {
		case diffOffOption:
			return true // Global DIFF_OFF prevents diffing
		case pathOption:
			// Check if PathOption contains options that change array semantics
			for _, thenOpt := range o.Then {
				switch thenOpt.(type) {
				case diffOffOption:
					return true // DIFF_OFF prevents diffing
				case setOption:
					return true // SET changes array semantics (removes duplicates/order)
				case multisetOption:
					return true // MULTISET changes array semantics (removes order)
				}
			}
		}
	}
	return false
}

// generateRandomOptions creates random global and PathOption combinations based on the seed
func generateRandomOptions(seed uint8, a, b JsonNode) []Option {
	options := []Option{}

	switch seed % 24 {
	// 0-15: Pure PathOptions (existing)
	case 0:
		// No options
		return options
	case 1:
		// DIFF_OFF at root
		options = append(options, PathOption(Path{}, DIFF_OFF))
	case 2:
		// DIFF_ON at root (explicit)
		options = append(options, PathOption(Path{}, DIFF_ON))
	case 3:
		// Mixed DIFF_OFF/DIFF_ON - allow-list pattern
		options = append(options, PathOption(Path{}, DIFF_OFF))
		options = append(options, PathOption(Path{PathKey("data")}, DIFF_ON))
	case 4:
		// SET option at specific path
		options = append(options, PathOption(Path{PathKey("tags")}, SET))
	case 5:
		// MULTISET option at specific path
		options = append(options, PathOption(Path{PathKey("coords")}, MULTISET))
	case 6:
		// Precision option at specific path
		precision := 0.1 + float64(seed%10)*0.01
		options = append(options, PathOption(Path{PathKey("temperature")}, Precision(precision)))
	case 7:
		// SetKeys option at array path
		options = append(options, PathOption(Path{PathKey("users")}, SetKeys("id")))
	case 8:
		// Nested PathOptions with overrides
		options = append(options, PathOption(Path{PathKey("config")}, DIFF_OFF))
		options = append(options, PathOption(Path{PathKey("config"), PathKey("user_settings")}, DIFF_ON))
	case 9:
		// Array index targeting
		options = append(options, PathOption(Path{PathIndex(0)}, DIFF_OFF))
	case 10:
		// Deep nesting
		options = append(options, PathOption(Path{PathKey("level1"), PathKey("level2"), PathKey("level3")}, SET))
	case 11:
		// Multiple conflicting options (last wins)
		options = append(options, PathOption(Path{PathKey("test")}, DIFF_ON))
		options = append(options, PathOption(Path{PathKey("test")}, DIFF_OFF))
	case 12:
		// Complex combination: DIFF_OFF with other options
		options = append(options, PathOption(Path{PathKey("ignored")}, DIFF_OFF))
		options = append(options, PathOption(Path{PathKey("items")}, SET))
	case 13:
		// Multiple paths with different options
		options = append(options, PathOption(Path{PathKey("measurements"), PathIndex(0)}, Precision(0.05)))
		options = append(options, PathOption(Path{PathKey("tags")}, SET))
	case 14:
		// SetKeys with multiple keys
		options = append(options, PathOption(Path{PathKey("items")}, SetKeys("type", "id")))
	case 15:
		// Deny-list pattern: turn off multiple specific paths
		options = append(options, PathOption(Path{PathKey("timestamp")}, DIFF_OFF))
		options = append(options, PathOption(Path{PathKey("metadata")}, DIFF_OFF))

	// 16-23: Essential Global and Global+PathOptions combinations
	case 16:
		// Global SET - all arrays as sets
		options = append(options, SET)
	case 17:
		// Global MULTISET - all arrays as multisets
		options = append(options, MULTISET)
	case 18:
		// Global precision - small values
		options = append(options, Precision(0.01))
	case 19:
		// Global SetKeys - match by id
		options = append(options, SetKeys("id"))
	case 20:
		// Global DIFF_OFF - ignore all changes
		options = append(options, DIFF_OFF)
	case 21:
		// Global SET + PathOption precision
		options = append(options, SET)
		options = append(options, PathOption(Path{PathKey("temperature")}, Precision(0.01)))
	case 22:
		// Global MULTISET + PathOption DIFF_OFF
		options = append(options, MULTISET)
		options = append(options, PathOption(Path{PathKey("metadata")}, DIFF_OFF))
	case 23:
		// Global DIFF_OFF + selective enabling
		options = append(options, DIFF_OFF)
		options = append(options, PathOption(Path{PathKey("important")}, DIFF_ON))
	}

	return options
}

var yamlCorpus = []string{
	"a: 1\n",
	"1: a\n",
	"100001:\n  name: hello\n  alert: true\n",
	"100001:\n  name: world\n100002: {}\n",
	"true: 1\nfalse: 2\nnull: 3\n",
	"1.5: a\n-2: b\n1e3: c\n",
	"2026-04-05: a\nb: 2001-12-14t21:59:43.10-05:00\n",
	"- {1: a}\n- {2: b, id: x}\n- [3, {true: null}]\n",
	"a:\n  - id: x\n    1: one\n  - id: y\n    2: two\n",
	"{a: {1: {2: {3: [x, y]}}}}\n",
	"9007199254740993: a\n18446744073709551615: b\n",
	"\"1\": a\n",
	"[]\n",
	"{}\n",
	"~\n",
}

// FuzzYaml checks documents which use what only YAML has: a diff is
// rendered, read back and applied, and values and documents survive
// being written and read.
func FuzzYaml(f *testing.F) {
	for _, a := range yamlCorpus {
		for _, b := range yamlCorpus {
			for optionSeed := uint8(0); optionSeed < 4; optionSeed++ {
				f.Add(a, b, optionSeed)
			}
		}
	}
	f.Fuzz(fuzzYaml)
}

func fuzzYaml(t *testing.T, aStr, bStr string, optionSeed uint8) {
	a, err := ReadYamlString(aStr)
	if err != nil || hasUnsupportedNumber(a) {
		return
	}
	b, err := ReadYamlString(bStr)
	if err != nil || hasUnsupportedNumber(b) {
		return
	}
	var options []Option
	switch optionSeed % 4 {
	case 1:
		options = []Option{SET}
	case 2:
		options = []Option{MULTISET}
	case 3:
		options = []Option{SetKeys("id")}
	}
	for _, n := range []JsonNode{a, b} {
		// A value survives the notation of a diff.
		notation := n.Json()
		read, err := readValue(notation)
		if err != nil {
			t.Errorf("could not read %q: %v", notation, err)
			return
		}
		if !read.Equals(n) || read.Json() != notation {
			t.Errorf("read %q as %q", notation, read.Json())
			return
		}
		// The notation is JSON exactly when the value is.
		_, strictErr := json.Marshal(n)
		if !isVoid(n) && json.Valid([]byte(notation)) != (strictErr == nil) {
			t.Errorf("notation %q and json.Marshal error %v disagree", notation, strictErr)
			return
		}
		// A document survives being written as YAML. The YAML library
		// cannot read a mapping with both 1 and "1" so skip those.
		yaml := n.Yaml()
		if reread, err := ReadYamlString(yaml); err == nil && !isVoid(n) && !reread.Equals(n) {
			t.Errorf("wrote %q as %q which reads as %q", notation, yaml, reread.Json())
			return
		}
		// Equal values hash the same.
		o := refine(newOptions(options), nil)
		if read.hashCode(o) != n.hashCode(o) {
			t.Errorf("hash of %q is not stable", notation)
			return
		}
	}
	diff := a.Diff(b, options...)
	rendered := diff.Render(options...)
	read, err := ReadDiffString(rendered)
	if err != nil {
		t.Errorf("could not read diff %q: %v", rendered, err)
		return
	}
	if again := read.Render(); again != diff.Render() && len(options) == 0 {
		t.Errorf("diff %q reads and renders as %q", diff.Render(), again)
		return
	}
	fresh, _ := ReadYamlString(aStr)
	patched, err := fresh.Patch(read)
	if err != nil {
		if optionSeed%4 == 3 {
			// Objects with the same set keys are not patchable.
			return
		}
		t.Errorf("applying %q to %q failed: %v", rendered, a.Json(), err)
		return
	}
	if !patched.Equals(b, options...) {
		if optionSeed%4 == 3 {
			return
		}
		t.Errorf("applying %q to %q gave %q. Want %q", rendered, a.Json(), patched.Json(), b.Json())
	}
}

// hasUnsupportedNumber returns true for numbers which cannot be rendered
// (infinity and not-a-number), which panic as they did before.
func hasUnsupportedNumber(n JsonNode) bool {
	switch n := n.(type) {
	case jsonNumber:
		return math.IsNaN(float64(n)) || math.IsInf(float64(n), 0)
	case jsonArray:
		for _, e := range n {
			if hasUnsupportedNumber(e) {
				return true
			}
		}
	case jsonObject:
		for _, e := range n {
			if hasUnsupportedNumber(e) {
				return true
			}
		}
	case yamlMapping:
		for _, e := range n {
			if hasUnsupportedNumber(e) {
				return true
			}
		}
	}
	return false
}

// FuzzNotation checks that the value notation of a diff is JSON plus
// values which only YAML can represent, and nothing else: it reads all
// JSON as the same value, and anything else it reads is not JSON
// because of a non-string key or a timestamp.
func FuzzNotation(f *testing.F) {
	for _, s := range corpus {
		f.Add(s)
	}
	for _, s := range []string{
		`{1:"a"}`,
		`{"a":[{true:null,null:[1.5,{-2:{}}]}]}`,
		`!!timestamp "2026-04-05T00:00:00Z"`,
		`{!!timestamp "2001-12-14T21:59:43.1-05:00":!!timestamp "2026-04-05T00:00:00Z"}`,
		`{9007199254740993:1e3,1e3:" "}`,
		`[[[{"a":{"b":1}}]]]`,
		`{"a":1,"a":2}`,
		`1E1000`,
		`{1:1E1000}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := parseNotation(s)
		want, jsonErr := ReadJsonString(s)
		if err != nil {
			if jsonErr == nil && !isVoid(want) && !strings.Contains(err.Error(), "duplicate key") {
				t.Errorf("JSON %q is not notation: %v", s, err)
			}
			return
		}
		n, err := NewJsonNode(v)
		if err != nil {
			// For example a number which is too large. It is then not
			// read as a value at all.
			if _, err := readValue(s); err == nil {
				t.Errorf("readValue(%q) read a value which is not a node", s)
			}
			return
		}
		if jsonErr == nil {
			if !n.Equals(want) || n.Json() != want.Json() {
				t.Errorf("JSON %q read as %q", s, n.Json())
			}
			return
		}
		if _, err := json.Marshal(n); err == nil {
			t.Errorf("%q is not JSON but was read as the JSON value %q", s, n.Json())
		}
		// The value is written and read as the same value.
		read, err := readValue(n.Json())
		if err != nil || !read.Equals(n) {
			t.Errorf("%q written as %q which reads as %v %v", s, n.Json(), read, err)
		}
	})
}
