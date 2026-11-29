package jd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// The jd value notation is JSON with two extensions for values which
// only YAML can represent:
//
//   - The key of an object member can be any scalar, not just a
//     string: {100001:"a",true:"b",null:"c"}
//   - A timestamp is the tag !!timestamp followed by a string:
//     !!timestamp "2001-12-14T21:59:43Z"
//
// Every JSON text is valid notation with the same meaning, so the
// notation is only ever used when JSON cannot say it.

// renderNotation renders a raw value in the jd value notation.
func renderNotation(i interface{}) string {
	var b bytes.Buffer
	writeNotation(&b, i)
	return b.String()
}

func writeNotation(b *bytes.Buffer, i interface{}) {
	switch v := i.(type) {
	case rawMapping:
		b.WriteByte('{')
		for n, p := range v {
			if n > 0 {
				b.WriteByte(',')
			}
			b.WriteString(p.key.notation())
			b.WriteByte(':')
			writeNotation(b, p.value)
		}
		b.WriteByte('}')
	case rawTimestamp:
		b.WriteString(timestampNotation(string(v)))
	case map[string]interface{}:
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for n, k := range keys {
			if n > 0 {
				b.WriteByte(',')
			}
			b.WriteString(stringKey(k).notation())
			b.WriteByte(':')
			writeNotation(b, v[k])
		}
		b.WriteByte('}')
	case []interface{}:
		b.WriteByte('[')
		for n, e := range v {
			if n > 0 {
				b.WriteByte(',')
			}
			writeNotation(b, e)
		}
		b.WriteByte(']')
	default:
		s, err := json.Marshal(v)
		if err != nil {
			panic(err)
		}
		b.Write(s)
	}
}

// maxNotationDepth matches the nesting limit of encoding/json.
const maxNotationDepth = 10000

// parseNotation reads a value in the jd value notation into native
// Golang values which NewJsonNode accepts. Numbers are json.Number so
// integer keys keep their exact digits. Objects are map[string]any when
// every key is a string and map[any]any otherwise.
func parseNotation(s string) (interface{}, error) {
	p := &notationParser{s: s}
	v, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i < len(p.s) {
		return nil, p.errorf("unexpected %q after value", p.s[p.i])
	}
	return v, nil
}

type notationParser struct {
	s string
	i int
}

func (p *notationParser) errorf(format string, a ...interface{}) error {
	return fmt.Errorf("invalid value at offset %v: %v", p.i, fmt.Sprintf(format, a...))
}

func (p *notationParser) space() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\r', '\n':
			p.i++
		default:
			return
		}
	}
}

func (p *notationParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *notationParser) value(depth int) (interface{}, error) {
	if depth >= maxNotationDepth {
		return nil, p.errorf("exceeded max depth")
	}
	p.space()
	switch p.peek() {
	case '{':
		return p.object(depth)
	case '[':
		return p.array(depth)
	default:
		return p.scalar()
	}
}

// scalar reads a string, number, boolean, null or timestamp.
func (p *notationParser) scalar() (interface{}, error) {
	rest := p.s[p.i:]
	switch {
	case p.peek() == '"':
		return p.str()
	case strings.HasPrefix(rest, timestampTag):
		p.i += len(timestampTag)
		if c := p.peek(); c != ' ' && c != '\t' {
			return nil, p.errorf("expected space after %v", timestampTag)
		}
		p.space()
		if p.peek() != '"' {
			return nil, p.errorf("expected string after %v", timestampTag)
		}
		s, err := p.str()
		if err != nil {
			return nil, err
		}
		t, err := time.Parse(timestampLayout, s)
		if err != nil {
			return nil, p.errorf("invalid timestamp %q", s)
		}
		return t, nil
	}
	// The rest are bare tokens which end at a delimiter.
	end := p.i
	for end < len(p.s) && !strings.ContainsRune(" \t\r\n,:]}", rune(p.s[end])) {
		end++
	}
	token := p.s[p.i:end]
	switch token {
	case "":
		if p.i == len(p.s) {
			return nil, p.errorf("unexpected end of value")
		}
		return nil, p.errorf("unexpected %q", p.s[p.i])
	case "null":
		p.i = end
		return nil, nil
	case "true":
		p.i = end
		return true, nil
	case "false":
		p.i = end
		return false, nil
	}
	// Anything else must be a JSON number.
	var n json.Number
	if c := token[0]; (c != '-' && (c < '0' || c > '9')) || json.Unmarshal([]byte(token), &n) != nil {
		return nil, p.errorf("unexpected %q", token)
	}
	p.i = end
	return n, nil
}

func (p *notationParser) str() (string, error) {
	end := p.i + 1
	for end < len(p.s) && p.s[end] != '"' {
		if p.s[end] == '\\' {
			end++
		}
		end++
	}
	if end >= len(p.s) {
		return "", p.errorf("unterminated string")
	}
	var s string
	if err := json.Unmarshal([]byte(p.s[p.i:end+1]), &s); err != nil {
		return "", p.errorf("invalid string: %v", err)
	}
	p.i = end + 1
	return s, nil
}

func (p *notationParser) array(depth int) (interface{}, error) {
	p.i++ // [
	a := []interface{}{}
	p.space()
	if p.peek() == ']' {
		p.i++
		return a, nil
	}
	for {
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		a = append(a, v)
		p.space()
		switch p.peek() {
		case ',':
			p.i++
		case ']':
			p.i++
			return a, nil
		default:
			return nil, p.errorf("expected , or ] in array")
		}
	}
}

func (p *notationParser) object(depth int) (interface{}, error) {
	p.i++ // {
	keys := []interface{}{}
	values := []interface{}{}
	seen := map[mappingKey]bool{}
	allStrings := true
	p.space()
	if p.peek() == '}' {
		p.i++
		return map[string]interface{}{}, nil
	}
	for {
		p.space()
		if c := p.peek(); c == '{' || c == '[' {
			return nil, p.errorf("object key must be a scalar")
		}
		k, err := p.scalar()
		if err != nil {
			return nil, err
		}
		mk, err := newMappingKey(k)
		if err != nil {
			return nil, p.errorf("%v", err)
		}
		if seen[mk] {
			return nil, p.errorf("duplicate key %v", mk.notation())
		}
		seen[mk] = true
		if mk.kind != keyString {
			allStrings = false
		}
		p.space()
		if p.peek() != ':' {
			return nil, p.errorf("expected : after object key")
		}
		p.i++
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
		values = append(values, v)
		p.space()
		switch p.peek() {
		case ',':
			p.i++
			continue
		case '}':
			p.i++
		default:
			return nil, p.errorf("expected , or } in object")
		}
		break
	}
	if allStrings {
		o := make(map[string]interface{}, len(keys))
		for i, k := range keys {
			o[k.(string)] = values[i]
		}
		return o, nil
	}
	m := make(map[interface{}]interface{}, len(keys))
	for i, k := range keys {
		m[k] = values[i]
	}
	return m, nil
}
