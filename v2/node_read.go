package jd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ReadJsonFile reads a file as JSON and constructs a JsonNode.
func ReadJsonFile(filename string) (JsonNode, error) {
	bytes, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	return unmarshal(bytes, json.Unmarshal)
}

// ReadYamlFile reads a file as YAML and constructs a JsonNode.
func ReadYamlFile(filename string) (JsonNode, error) {
	bytes, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	return unmarshalYaml(bytes)
}

// ReadJsonString reads a string as JSON and constructs a JsonNode.
func ReadJsonString(s string) (JsonNode, error) {
	return unmarshal([]byte(s), json.Unmarshal)
}

// ReadJsonString reads a string as YAML and constructs a JsonNode.
func ReadYamlString(s string) (JsonNode, error) {
	return unmarshalYaml([]byte(s))
}

func unmarshal(bytes []byte, fn func([]byte, interface{}) error) (JsonNode, error) {
	if strings.TrimSpace(string(bytes)) == "" {
		return voidNode{}, nil
	}
	var v interface{}
	err := fn(bytes, &v)
	if err != nil {
		return nil, err
	}
	n, err := NewJsonNode(v)
	if err != nil {
		return nil, err
	}
	return n, nil
}

// unmarshalYaml reads YAML exactly as unmarshal does and then checks
// what the decoder cannot: the decoder puts a mapping with non-string
// keys into a native map, where two keys which resolve to the same
// value (0x10 and 16) silently become one.
func unmarshalYaml(bytes []byte) (JsonNode, error) {
	if strings.TrimSpace(string(bytes)) == "" {
		return voidNode{}, nil
	}
	var v interface{}
	err := yaml.Unmarshal(bytes, &v)
	if err != nil {
		return nil, err
	}
	if hasNonStringKey(v) {
		var doc yaml.Node
		err := yaml.Unmarshal(bytes, &doc)
		if err != nil { //jd:nocover — the same bytes were just parsed
			return nil, err
		}
		err = checkYamlKeys(&doc)
		if err != nil {
			return nil, err
		}
	}
	n, err := NewJsonNode(v)
	if err != nil {
		return nil, err
	}
	return n, nil
}

// hasNonStringKey returns true if a decoded YAML value has a mapping
// with a key which is not a string. Only such documents can hold
// anything which is not JSON compatible.
func hasNonStringKey(v interface{}) bool {
	switch v := v.(type) {
	case map[interface{}]interface{}:
		return true
	case map[string]interface{}:
		for _, e := range v {
			if hasNonStringKey(e) {
				return true
			}
		}
	case []interface{}:
		for _, e := range v {
			if hasNonStringKey(e) {
				return true
			}
		}
	}
	return false
}

// checkYamlKeys returns an error if any mapping in the document has two
// non-string keys which are the same key, or a key jd does not support.
// The decoder has already rejected duplicate string keys.
func checkYamlKeys(n *yaml.Node) error {
	if n.Kind == yaml.MappingNode {
		seen := map[mappingKey]*yaml.Node{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if k.Kind == yaml.AliasNode {
				k = k.Alias
			}
			if k.Kind != yaml.ScalarNode {
				continue //jd:nocover — the decoder rejects collections as keys
			}
			var v interface{}
			if err := k.Decode(&v); err != nil {
				continue //jd:nocover — the decoder already decoded this scalar
			}
			if _, ok := v.(string); ok {
				continue
			}
			key, err := newMappingKey(v)
			if err != nil {
				return fmt.Errorf("yaml: line %v: %v", k.Line, err)
			}
			if prev, ok := seen[key]; ok {
				return fmt.Errorf(
					"yaml: line %v: mapping key %q is the same key as %q at line %v",
					k.Line, k.Value, prev.Value, prev.Line)
			}
			seen[key] = k
		}
	}
	for _, c := range n.Content {
		if err := checkYamlKeys(c); err != nil {
			return err
		}
	}
	return nil
}
