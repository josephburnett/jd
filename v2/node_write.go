package jd

import (
	"encoding/json"
	"errors"

	"go.yaml.in/yaml/v3"
)

// errNotJSON is returned when marshaling a value which only YAML can
// represent: a mapping with a key that is not a string or a timestamp.
type errNotJSON struct {
	reason string
}

func (e errNotJSON) Error() string {
	return e.reason
}

// renderJson renders a raw value as JSON. A value which only YAML can
// represent is rendered in the jd value notation, which is JSON extended
// with non-string keys and timestamps, because the function cannot
// fail. Use marshalJsonStrict when the output must be JSON.
func renderJson(i interface{}) string {
	s, err := json.Marshal(i)
	if err != nil {
		var notJSON errNotJSON
		if errors.As(err, &notJSON) {
			return renderNotation(i)
		}
		panic(err)
	}
	return string(s)
}

// marshalJsonStrict renders a raw value as JSON or returns an error if
// only YAML can represent it.
func marshalJsonStrict(i interface{}) ([]byte, error) {
	s, err := json.Marshal(i)
	if err != nil {
		var notJSON errNotJSON
		if errors.As(err, &notJSON) {
			return nil, notJSON
		}
		return nil, err //jd:nocover — raw values are JSON-safe types
	}
	return s, nil
}

func renderYaml(i interface{}) string {
	s, err := yaml.Marshal(i)
	if err != nil {
		panic(err)
	}
	return string(s)
}

// marshalValue renders a value as it appears in a diff: JSON, or the jd
// value notation for a value which only YAML can represent.
func marshalValue(n JsonNode) []byte {
	s, err := json.Marshal(n)
	if err != nil {
		var notJSON errNotJSON
		if errors.As(err, &notJSON) {
			return []byte(renderNotation(rawInOrder(n)))
		}
		panic(err)
	}
	return s
}

// rawInOrder is the raw value with the elements of arrays in the order
// they have in the node, which is how json.Marshal walks a node. The
// raw value of a set is sorted instead, and a set which is removed
// whole must be written in document order to be found by a patch.
func rawInOrder(n JsonNode) interface{} {
	var elements []JsonNode
	switch n := n.(type) {
	case jsonArray:
		elements = n
	case jsonList:
		elements = n
	case jsonSet:
		elements = n
	case jsonMultiset:
		elements = n
	default:
		return n.raw()
	}
	a := make([]interface{}, len(elements))
	for i, e := range elements {
		a[i] = rawInOrder(e)
	}
	return a
}
