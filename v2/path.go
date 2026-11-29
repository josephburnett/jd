package jd

import (
	"encoding/json"
	"fmt"
	"strings"
)

type PathElement interface {
	isPathElement()
}

type PathIndex int
type PathKey string
type PathAllKeys struct{}
type PathSet struct{}
type PathMultiset struct{}
type PathSetKeys map[string]JsonNode
type PathMultisetKeys map[string]JsonNode
type PathAllValues struct{}

// PathScalarKey selects a pair of an object by a key which is not a
// string: a number, boolean, null or timestamp. Only YAML has such keys.
// In a path it is written as an array holding the key, for example
// [100001] or [true]. A string key is always a PathKey.
type PathScalarKey struct {
	key mappingKey
}

// Value returns the key as a native Golang value: nil, bool, int64,
// uint64, float64 or time.Time.
func (k PathScalarKey) Value() interface{} {
	return k.key.native()
}

// String returns the key as it is written in a path, without the
// enclosing array.
func (k PathScalarKey) String() string {
	return k.key.notation()
}

// MarshalJSON renders the path element as it is written in a path. A
// timestamp key cannot be written in JSON and returns an error.
func (k PathScalarKey) MarshalJSON() ([]byte, error) {
	if k.key.kind == keyTimestamp {
		return nil, fmt.Errorf("timestamp key %v cannot be represented in JSON", k.key.text)
	}
	return []byte("[" + k.key.notation() + "]"), nil
}

func (_ PathIndex) isPathElement()        {}
func (_ PathKey) isPathElement()          {}
func (_ PathAllKeys) isPathElement()      {}
func (_ PathSet) isPathElement()          {}
func (_ PathMultiset) isPathElement()     {}
func (_ PathSetKeys) isPathElement()      {}
func (_ PathMultisetKeys) isPathElement() {}
func (_ PathAllValues) isPathElement()    {}
func (_ PathScalarKey) isPathElement()    {}

func newPathSetKeys(o jsonObject, opts *options) PathSetKeys {
	setKeys, ok := getOption[setKeysOption](opts)
	if !ok || setKeys == nil {
		return PathSetKeys(o)
	}
	key := newJsonObject()
	for _, k := range *setKeys {
		v, ok := o[k]
		if ok {
			key[k] = v
		} else {
			key[k] = jsonNull{}
		}
	}
	return PathSetKeys(key)
}

type Path []PathElement

func NewPath(n JsonNode) (Path, error) {
	if n == nil {
		return nil, nil
	}
	a, ok := n.(jsonArray)
	if !ok {
		return nil, fmt.Errorf("path must be an array. got %T", n)
	}
	p := make(Path, len(a))
	for i, e := range a {
		switch e := e.(type) {
		case jsonString:
			p[i] = PathKey(e)
		case jsonNumber:
			p[i] = PathIndex(e)
		case jsonObject:
			if len(e) == 0 {
				p[i] = PathSet{}
			} else {
				p[i] = PathSetKeys(e)
			}
		case jsonArray:
			switch len(e) {
			case 0:
				p[i] = PathMultiset{}
			case 1:
				switch k := e[0].(type) {
				case jsonNumber:
					// A whole number larger than 2^53 is not exact
					// here. readPath keeps the digits.
					key, _ := numberKeyFromFloat(float64(k))
					p[i] = PathScalarKey{key: key}
					continue
				case jsonBool:
					key, _ := newMappingKey(bool(k))
					p[i] = PathScalarKey{key: key}
					continue
				case jsonNull:
					p[i] = PathScalarKey{key: mappingKey{kind: keyNull}}
					continue
				case yamlTimestamp:
					p[i] = PathScalarKey{key: mappingKey{kind: keyTimestamp, text: string(k)}}
					continue
				}
				o, ok := e[0].(jsonObject)
				if !ok {
					return nil, fmt.Errorf("multiset keys must be an object. got %T", e[0])
				}
				p[i] = PathMultisetKeys(o)
			default:
				return nil, fmt.Errorf("multiset path element must have length 0 or 1. got %v", len(e))
			}
		default:
			return nil, fmt.Errorf("path element must be a number, object or array. got %T", e)
		}
	}
	return p, nil
}

// JsonNode returns the path as a JSON array. A PathScalarKey with a whole
// number larger than 2^53 is approximate because numbers are floats.
func (p Path) JsonNode() JsonNode {
	a := make(jsonArray, len(p))
	for i, e := range p {
		switch e := e.(type) {
		case PathKey:
			a[i] = jsonString(e)
		case PathIndex:
			a[i] = jsonNumber(e)
		case PathSet:
			a[i] = jsonObject{}
		case PathMultiset:
			a[i] = jsonArray{}
		case PathSetKeys:
			a[i] = jsonObject(e)
		case PathMultisetKeys:
			a[i] = jsonArray{jsonObject(e)}
		case PathScalarKey:
			a[i] = jsonArray{e.key.node()}
		default:
			panic(fmt.Sprintf("path element should be a closed set. got %T", e))
		}
	}
	return a
}

func (p Path) next() (PathElement, []Option, Path) {
	if len(p) == 0 {
		return nil, nil, nil
	}
	rest := p[1:]
	switch e := p[0].(type) {
	case PathKey, PathScalarKey:
		return p[0], []Option{}, rest
	case PathIndex:
		return p[0], nil, rest
	case PathSet:
		return p[0], []Option{setOption{}}, rest
	case PathMultiset:
		return p[0], []Option{multisetOption{}}, rest
	case PathSetKeys:
		return p[0], []Option{setOption{}}, rest
	case PathMultisetKeys:
		return p[0], []Option{multisetOption{}}, rest
	default:
		panic(fmt.Sprintf("path element should be a closed set. got %T", e))
	}
}

func (p Path) isLeaf() bool {
	if len(p) == 0 {
		return true
	}
	if len(p) > 1 {
		return false
	}
	switch p[0].(type) {
	case PathSet, PathSetKeys, PathMultiset, PathMultisetKeys:
		return true
	default:
		return false
	}
}

func (p Path) clone() Path {
	p2 := make(Path, len(p))
	for i, e := range p {
		p2[i] = e
	}
	return p2
}

// render writes the path as it appears in a diff. It is the JSON of
// JsonNode except that a PathScalarKey is written from the key itself
// to keep every digit of an integer key.
func (p Path) render() string {
	exact := false
	for _, e := range p {
		if _, ok := e.(PathScalarKey); ok {
			exact = true
		}
	}
	if !exact {
		return p.JsonNode().Json()
	}
	elements := make([]string, len(p))
	for i, e := range p {
		if k, ok := e.(PathScalarKey); ok {
			elements[i] = "[" + k.String() + "]"
		} else {
			elements[i] = p[i : i+1].JsonNode().(jsonArray)[0].Json()
		}
	}
	return "[" + strings.Join(elements, ",") + "]"
}

// readPath reads a path as it appears in a diff. It is NewPath of the
// JSON except that the key of a PathScalarKey is read from the text.
func readPath(s string) (Path, error) {
	n, jsonErr := ReadJsonString(s)
	var tree interface{}
	if jsonErr == nil {
		a, _ := n.(jsonArray)
		exact := false
		for _, e := range a {
			if k, ok := e.(jsonArray); ok && len(k) == 1 {
				if _, ok := k[0].(jsonNumber); ok {
					exact = true
				}
			}
		}
		if !exact {
			return NewPath(n)
		}
		// Read the numbers again without converting them to floats.
		d := json.NewDecoder(strings.NewReader(s))
		d.UseNumber()
		if err := d.Decode(&tree); err != nil { //jd:nocover — the same text was just parsed
			return nil, err
		}
	} else {
		// A path with a timestamp key is not JSON.
		// Anything else which is not JSON is the same error as before.
		invalid := fmt.Errorf("Invalid path. %v", jsonErr.Error())
		var err error
		tree, err = parseNotation(s)
		if err != nil {
			return nil, invalid
		}
		n, err = NewJsonNode(tree)
		if err != nil { //jd:nocover — parseNotation only returns supported types
			return nil, invalid
		}
		if _, err := NewPath(n); err != nil {
			return nil, invalid
		}
	}
	p, err := NewPath(n)
	if err != nil { //jd:nocover — the path was checked above
		return nil, err
	}
	a, _ := tree.([]interface{})
	for i, e := range a {
		if k, ok := e.([]interface{}); ok && len(k) == 1 {
			if number, ok := k[0].(json.Number); ok {
				key, err := numberKeyFromText(string(number))
				if err != nil { //jd:nocover — NewPath accepted the same number
					return nil, err
				}
				p[i] = PathScalarKey{key: key}
			}
		}
	}
	return p, nil
}
