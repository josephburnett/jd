package jd

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestNotation(t *testing.T) {
	// Each value is read and rendered back in canonical form.
	for in, want := range map[string]string{
		`{100001:"a"}`:                       `{100001:"a"}`,
		` { 1 : "a" , "b" : [ 2 ] } `:        `{1:"a","b":[2]}`,
		`{true:1,false:2,null:3}`:            `{null:3,false:2,true:1}`,
		`{1.0:"a"}`:                          `{1:"a"}`,
		`{1e3:"a"}`:                          `{1000:"a"}`,
		`{-0.5:"a"}`:                         `{-0.5:"a"}`,
		`{9007199254740993:"a"}`:             `{9007199254740993:"a"}`,
		`{"z":1,2:{"y":[],3:{}}}`:            `{2:{3:{},"y":[]},"z":1}`,
		`[{1:[{2:"\u00e9\"\\"}]}]`:           `[{1:[{2:"é\"\\"}]}]`,
		"[\t{1:\r\n2}]":                      `[{1:2}]`,
		`!!timestamp "2026-04-05T00:00:00Z"`: `!!timestamp "2026-04-05T00:00:00Z"`,
		`{"a":!!timestamp	"2001-12-14T21:59:43.1-05:00"}`:    `{"a":!!timestamp "2001-12-14T21:59:43.1-05:00"}`,
		`{!!timestamp "2026-04-05T00:00:00Z":[null,true,1]}`: `{!!timestamp "2026-04-05T00:00:00Z":[null,true,1]}`,
		`{1:{"<":"&"}}`: `{1:{"\u003c":"\u0026"}}`,
	} {
		n, err := readValue(in)
		if err != nil {
			t.Errorf("readValue(%v): %v", in, err)
			continue
		}
		if got := n.Json(); got != want {
			t.Errorf("readValue(%v).Json() = %v. Want %v", in, got, want)
		}
		if got := string(marshalValue(n)); got != want {
			t.Errorf("marshalValue(%v) = %v. Want %v", in, got, want)
		}
	}
	// What is neither JSON nor notation is the JSON error as before.
	for _, in := range []string{
		`{1:"a"`,
		`{1:"a"} x`,
		`{1}`,
		`{1:}`,
		`{1:"a",}`,
		`{1:"a" 2:"b"}`,
		`{[1]:"a"}`,
		`{{}:"a"}`,
		`{1:"a",1:"b"}`,
		`{1:"a",1.0:"b"}`,
		`{"a":1,"a":2,3:4}`,
		`{01:"a"}`,
		`{+1:"a"}`,
		`{-:"a"}`,
		`{1e999:"a"}`,
		`{.5:"a"}`,
		`{a:1}`,
		`{True:1}`,
		`{nul:1}`,
		`{1:"a}`,
		`{1:"a\"}`,
		`{1:"\x"}`,
		`{1:"a` + "\n" + `"}`,
		`[1,{2:3}`,
		`[1,{2:3},]`,
		`[{2:3} 1]`,
		`!!timestamp`,
		`!!timestamp"2026-04-05T00:00:00Z"`,
		`!!timestamp 2026-04-05T00:00:00Z`,
		`!!timestamp "2026-04-05"`,
		`!!timestamp "2026-04-05T00:00:00Z`,
		`!!str "a"`,
		`{1:`,
		`{`,
		`[`,
		`foo`,
		`,`,
		strings.Repeat(`[`, maxNotationDepth) + `{1:2}`,
	} {
		_, jsonErr := ReadJsonString(in)
		if jsonErr == nil {
			t.Fatalf("%v is JSON", in)
		}
		_, err := readValue(in)
		if err == nil || err.Error() != jsonErr.Error() {
			t.Errorf("readValue(%v) error = %v. Want %v", in, err, jsonErr)
		}
		if _, err := parseNotation(in); err == nil || !strings.HasPrefix(err.Error(), "invalid value at offset ") {
			t.Errorf("parseNotation(%v) error = %v", in, err)
		}
	}
	// A number which is too large is the JSON error as before.
	for _, in := range []string{`1e1000`, `{1:1e1000}`, `{"a":1e1000}`} {
		_, jsonErr := ReadJsonString(in)
		_, err := readValue(in)
		if jsonErr == nil || err == nil || err.Error() != jsonErr.Error() {
			t.Errorf("readValue(%v) error = %v. Want %v", in, err, jsonErr)
		}
	}
	// A diff with such a value reports the JSON error.
	_, err := ReadDiffString("@ [\"a\"]\n+ {1:}\n")
	want := "invalid diff at line 2. Invalid value. invalid character '1' looking for beginning of object key string"
	if err == nil || err.Error() != want {
		t.Errorf("error = %v. Want %v", err, want)
	}
}

// TestNotationIsJsonSuperset checks that the notation reads every JSON
// text as the same value, and that what it renders is JSON whenever the
// value is.
func TestNotationIsJsonSuperset(t *testing.T) {
	for _, s := range append(corpus,
		`[1,-2.5e-3,"a\u0000\"\\\/\b\f\n\r\t",true,false,null,{"a":{"b":[[],{}]}}]`,
		` [ 1 , { "a" : null } ] `,
		`1E5`,
		`-0`,
		`"😀"`,
	) {
		if strings.TrimSpace(s) == "" {
			continue
		}
		want, err := ReadJsonString(s)
		if err != nil {
			t.Fatal(err)
		}
		v, err := parseNotation(s)
		if err != nil {
			t.Errorf("parseNotation(%v): %v", s, err)
			continue
		}
		got, err := NewJsonNode(v)
		if err != nil || !got.Equals(want) || got.Json() != want.Json() {
			t.Errorf("parseNotation(%v) = %v %v. Want %v", s, got, err, want.Json())
		}
		if rendered := renderNotation(want.raw()); rendered != want.Json() {
			t.Errorf("renderNotation(%v) = %v. Want %v", s, rendered, want.Json())
		}
	}
}

func TestRenderValuePanics(t *testing.T) {
	for name, f := range map[string]func(){
		"marshalValue":   func() { marshalValue(jsonNumber(math.Inf(1))) },
		"renderNotation": func() { renderNotation(math.Inf(1)) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%v: expected panic", name)
				}
			}()
			f()
		}()
	}
	if _, err := json.Marshal(jsonObject{"a": jsonNumber(1)}); err != nil {
		t.Errorf("json.Marshal: %v", err)
	}
}
