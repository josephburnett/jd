package jd

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// yamlMapping is a mapping whose keys can be any scalar. It is the YAML
// form of an object. jsonObject remains the representation of mappings
// with only string keys, which is all JSON can express, so JSON
// documents never contain a yamlMapping. The two types are one kind of
// container: they are equal when they have the same pairs, they diff
// recursively against each other and they hash the same.
type yamlMapping map[mappingKey]JsonNode

var _ JsonNode = yamlMapping{}

// mappingNode is implemented by both kinds of mapping.
type mappingNode interface {
	JsonNode
	ident(opts *options) [8]byte
	pathIdent(pathObject jsonObject, opts *options) [8]byte
	stringKeys() jsonObject
}

var _ mappingNode = jsonObject{}
var _ mappingNode = yamlMapping{}

// asMapping views either kind of mapping as a yamlMapping. The view of
// a jsonObject is a shallow copy.
func asMapping(n JsonNode) (yamlMapping, bool) {
	switch n := n.(type) {
	case yamlMapping:
		return n, true
	case jsonObject:
		m := make(yamlMapping, len(n))
		for k, v := range n {
			m[stringKey(k)] = v
		}
		return m, true
	default:
		return nil, false
	}
}

func isMapping(n JsonNode) bool {
	_, ok := n.(mappingNode)
	return ok
}

func (o jsonObject) stringKeys() jsonObject {
	return o
}

// stringKeys returns the pairs with string keys. Set keys are named by
// strings so only these can identify a mapping in a set.
func (m yamlMapping) stringKeys() jsonObject {
	o := newJsonObject()
	for k, v := range m {
		if k.kind == keyString {
			o[k.text] = v
		}
	}
	return o
}

func (m yamlMapping) sortedKeys() []mappingKey {
	keys := make([]mappingKey, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sortMappingKeys(keys)
	return keys
}

func (m yamlMapping) Json(_ ...Option) string {
	return renderJson(m.raw())
}

func (m yamlMapping) MarshalJSON() ([]byte, error) {
	return marshalJsonStrict(m.raw())
}

func (m yamlMapping) Yaml(_ ...Option) string {
	return renderYaml(m.raw())
}

func (m yamlMapping) raw() interface{} {
	keys := m.sortedKeys()
	allStrings := true
	for _, k := range keys {
		if k.kind != keyString {
			allStrings = false
			break
		}
	}
	if allStrings {
		// Nothing YAML specific so render exactly as an object.
		return m.stringKeys().raw()
	}
	r := make(rawMapping, len(keys))
	for i, k := range keys {
		r[i] = rawPair{key: k, value: m[k].raw()}
	}
	return r
}

func (m1 yamlMapping) Equals(n JsonNode, opts ...Option) bool {
	o := refine(newOptions(opts), nil)
	return m1.equals(n, o)
}

func (m1 yamlMapping) equals(n JsonNode, o *options) bool {
	m2, ok := asMapping(n)
	if !ok {
		return false
	}
	if len(m1) != len(m2) {
		return false
	}
	for k, v1 := range m1 {
		v2, ok := m2[k]
		if !ok {
			return false
		}
		if !v1.equals(v2, o) {
			return false
		}
	}
	return true
}

func (m yamlMapping) hashCode(opts *options) [8]byte {
	a := []byte{0x00, 0x5D, 0x39, 0xA4, 0x18, 0x10, 0xEA, 0xD5} // same bytes as jsonObject
	for _, k := range m.sortedKeys() {
		keyHash := k.hashCode()
		a = append(a, keyHash[:]...)
		valueHash := m[k].hashCode(opts)
		a = append(a, valueHash[:]...)
	}
	return hash(a)
}

// ident is the identity of the mapping in a set. See jsonObject.ident.
func (m yamlMapping) ident(opts *options) [8]byte {
	keys, ok := getOption[setKeysOption](opts)
	if ok {
		id := m.stringKeys()
		for _, key := range []string(*keys) {
			if _, ok := id[key]; ok {
				return id.ident(opts)
			}
		}
	}
	// Without set keys the identity is the whole mapping, not just
	// the pairs with string keys.
	return m.hashCode(opts)
}

func (m yamlMapping) pathIdent(pathObject jsonObject, opts *options) [8]byte {
	return m.stringKeys().pathIdent(pathObject, opts)
}

func (m yamlMapping) Diff(n JsonNode, opts ...Option) Diff {
	op := newOptions(opts)
	return m.diff(n, make(Path, 0), op, getPatchStrategy(op))
}

func (m1 yamlMapping) diff(
	n JsonNode,
	path Path,
	opts *options,
	strategy patchStrategy,
) Diff {
	m2, ok := asMapping(n)
	if !ok {
		// Different types - use simple replace event
		events := generateSimpleEvents(m1, n, opts)
		processor := newobjectDiffProcessor(path, opts, strategy)
		return processor.ProcessEvents(events)
	}
	allKeys := make(map[mappingKey]bool, len(m1)+len(m2))
	for k := range m1 {
		allKeys[k] = true
	}
	for k := range m2 {
		allKeys[k] = true
	}
	keys := make([]mappingKey, 0, len(allKeys))
	for k := range allKeys {
		keys = append(keys, k)
	}
	sortMappingKeys(keys)

	d := Diff{}
	for _, k := range keys {
		pe := k.pathElement()
		v1, in1 := m1[k]
		v2, in2 := m2[k]
		refined := refine(opts, pe)
		keyPath := append(path.clone(), pe)
		switch {
		case in1 && in2:
			if v1.equals(v2, refined) {
				continue
			}
			if sameContainerType(v1, v2, opts) {
				// Always recurse so child options can turn diffing back on.
				d = append(d, v1.diff(v2, keyPath, refined, strategy)...)
				continue
			}
			if !refined.diffingOn {
				continue
			}
			d = append(d, mappingDiffElement(keyPath, []JsonNode{v1}, []JsonNode{v2}, v2, strategy))
		case in1:
			if !refined.diffingOn {
				continue
			}
			// Merge deletion is writing void to a node.
			d = append(d, mappingDiffElement(keyPath, []JsonNode{v1}, []JsonNode{}, voidNode{}, strategy))
		default:
			if !refined.diffingOn {
				continue
			}
			d = append(d, mappingDiffElement(keyPath, []JsonNode{}, []JsonNode{v2}, v2, strategy))
		}
	}
	return d
}

// mappingDiffElement builds the same elements as objectDiffProcessor:
// a remove and add for a strict diff or a single write for a merge.
func mappingDiffElement(path Path, remove, add []JsonNode, merge JsonNode, strategy patchStrategy) DiffElement {
	if strategy == mergePatchStrategy {
		return DiffElement{
			Metadata: Metadata{
				Merge: true,
			},
			Path: path,
			Add:  []JsonNode{merge},
		}
	}
	return DiffElement{
		Path:   path,
		Remove: remove,
		Add:    add,
	}
}

func (m yamlMapping) Patch(d Diff) (JsonNode, error) {
	return patchAll(m, d)
}

func (m yamlMapping) patch(
	pathBehind, pathAhead Path,
	before, oldValues, newValues, after []JsonNode,
	strategy patchStrategy,
) (JsonNode, error) {
	if (len(pathAhead) == 0) && (len(oldValues) > 1 || len(newValues) > 1) {
		return patchErrNonSetDiff(oldValues, newValues, pathBehind)
	}
	// Base case
	if len(pathAhead) == 0 {
		newValue := singleValue(newValues)
		if strategy == mergePatchStrategy {
			return newValue, nil
		}
		oldValue := singleValue(oldValues)
		if !m.Equals(oldValue) {
			return patchErrExpectValue(oldValue, m, pathBehind)
		}
		return newValue, nil
	}
	// Recursive case
	n, _, rest := pathAhead.next()
	var key mappingKey
	switch pe := n.(type) {
	case PathKey:
		key = stringKey(string(pe))
	case PathScalarKey:
		key = pe.key
	default:
		return nil, fmt.Errorf(
			"found %v at %v: expected JSON object",
			m.Json(), pathBehind)
	}
	nextNode, ok := m[key]
	if !ok {
		if strategy == mergePatchStrategy && len(rest) > 0 {
			// Create objects
			nextNode = newJsonObject()
		} else {
			nextNode = voidNode{}
		}
	}
	patchedNode, err := nextNode.patch(append(pathBehind, n), rest, before, oldValues, newValues, after, strategy)
	if err != nil {
		return nil, err
	}
	if isVoid(patchedNode) {
		// Delete a pair
		delete(m, key)
	} else {
		// Add or replace a pair
		m[key] = patchedNode
	}
	return m, nil
}

// rawPair and rawMapping are the raw form of a mapping which has a key
// that is not a string. The pairs are in key order. Unlike a native
// Golang map the raw form keeps the exact key, renders in a fixed order
// and refuses to render as JSON.
type rawPair struct {
	key   mappingKey
	value interface{}
}

type rawMapping []rawPair

func (r rawMapping) MarshalJSON() ([]byte, error) {
	// Name a key which is not a string. There always is one.
	key := r[0].key
	for _, p := range r {
		if p.key.kind != keyString {
			key = p.key
			break
		}
	}
	return nil, errNotJSON{fmt.Sprintf("mapping key %v is not a string and cannot be represented in JSON", key.notation())}
}

func (r rawMapping) MarshalYAML() (interface{}, error) {
	return yamlNode(r)
}

// yamlNode builds the YAML node of a raw value which has a rawMapping
// in it. Scalars and the order of string keys are left to the encoder.
// Collections are built here because encoding each one on its own
// would encode a nested value once for every level above it.
func yamlNode(v interface{}) (*yaml.Node, error) {
	n := &yaml.Node{}
	switch v := v.(type) {
	case rawMapping:
		n.Kind = yaml.MappingNode
		n.Tag = "!!map"
		for _, p := range v {
			key := &yaml.Node{}
			if err := key.Encode(p.key.native()); err != nil { //jd:nocover — keys are scalars the encoder accepts
				return nil, err
			}
			value, err := yamlNode(p.value)
			if err != nil { //jd:nocover — raw values came from a decoder
				return nil, err
			}
			n.Content = append(n.Content, key, value)
		}
	case map[string]interface{}:
		// Encode the keys alone for their order and quoting.
		keys := make(map[string]interface{}, len(v))
		for k := range v {
			keys[k] = nil
		}
		if err := n.Encode(keys); err != nil { //jd:nocover — strings always encode
			return nil, err
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			var k string
			if err := n.Content[i].Decode(&k); err != nil { //jd:nocover — the key was just encoded from a string
				return nil, err
			}
			value, err := yamlNode(v[k])
			if err != nil { //jd:nocover — raw values came from a decoder
				return nil, err
			}
			n.Content[i+1] = value
		}
	case []interface{}:
		if len(v) == 0 {
			return n, n.Encode(v)
		}
		n.Kind = yaml.SequenceNode
		n.Tag = "!!seq"
		for _, e := range v {
			element, err := yamlNode(e)
			if err != nil { //jd:nocover — raw values came from a decoder
				return nil, err
			}
			n.Content = append(n.Content, element)
		}
	default:
		return n, n.Encode(v)
	}
	return n, nil
}
