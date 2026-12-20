package jd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// ReadJsonFile reads a file as JSON and constructs a JsonNode.
func ReadJsonFile(filename string) (JsonNode, error) {
	bytes, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	return unmarshal(bytes, unmarshalJSON)
}

// ReadYamlFile reads a file as YAML and constructs a JsonNode.
func ReadYamlFile(filename string) (JsonNode, error) {
	bytes, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	return unmarshal(bytes, yaml.Unmarshal)
}

// ReadJsonString reads a string as JSON and constructs a JsonNode.
func ReadJsonString(s string) (JsonNode, error) {
	return unmarshal([]byte(s), unmarshalJSON)
}

// ReadJsonString reads a string as YAML and constructs a JsonNode.
func ReadYamlString(s string) (JsonNode, error) {
	return unmarshal([]byte(s), yaml.Unmarshal)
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

func unmarshalJSON(data []byte, value interface{}) error {
	err := json.Unmarshal(data, value)
	if syntax, ok := err.(*json.SyntaxError); ok {
		line, column := jsonSyntaxLocation(data, syntax)
		return fmt.Errorf("%w at line %d, column %d", syntax, line, column)
	}
	return err
}

func jsonSyntaxLocation(data []byte, syntax *json.SyntaxError) (int, int) {
	offset := syntax.Offset
	message := syntax.Error()
	atEOF := message == "unexpected end of JSON input"
	// The JSON scanner feeds itself a space at EOF. A truncated escape,
	// literal, or exponent can report that space as the offending character.
	if offset == int64(len(data)) && offset > 0 && data[offset-1] != ' ' {
		atEOF = atEOF || strings.HasPrefix(message, "invalid character ' '")
	}
	if offset > 0 && !atEOF {
		offset-- // SyntaxError.Offset includes the offending byte.
	}
	before := data[:offset]
	line := 1 + bytes.Count(before, []byte{'\n'})
	lineStart := bytes.LastIndexByte(before, '\n') + 1
	return line, 1 + utf8.RuneCount(before[lineStart:])
}
