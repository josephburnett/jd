package jd

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

// keyKind is the type of a mapping key. The order of the constants is
// the order in which keys of different kinds are sorted.
type keyKind uint8

const (
	keyNull keyKind = iota
	keyBool
	keyNumber
	keyString
	keyTimestamp
)

// mappingKey is the key of a mapping: any YAML scalar. JSON object keys
// are the keyString subset. The text is canonical for the kind so two
// keys are the same key exactly when the structs are equal.
//
//   - keyNull: empty text.
//   - keyBool: "true" or "false".
//   - keyNumber: canonical decimal text. See numberKeyFromFloat.
//   - keyString: the string itself.
//   - keyTimestamp: RFC 3339 with nanoseconds, as written by time.Time.
type mappingKey struct {
	kind keyKind
	text string
}

const timestampLayout = time.RFC3339Nano

func stringKey(s string) mappingKey {
	return mappingKey{kind: keyString, text: s}
}

// numberKeyFromFloat builds a number key. Numbers are compared by value,
// as everywhere else in jd, so 1 and 1.0 are the same key. A whole
// number which fits in 64 bits is written as an integer. Anything else
// is written as the shortest JSON number which reads back as the same
// float.
func numberKeyFromFloat(f float64) (mappingKey, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return mappingKey{}, fmt.Errorf("unsupported key: %v is not a finite number", f)
	}
	if f == math.Trunc(f) {
		// The bounds are exact powers of two so the conversions
		// below are exact.
		if f >= -9223372036854775808.0 && f < 9223372036854775808.0 {
			return mappingKey{kind: keyNumber, text: strconv.FormatInt(int64(f), 10)}, nil
		}
		if f >= 9223372036854775808.0 && f < 18446744073709551616.0 {
			return mappingKey{kind: keyNumber, text: strconv.FormatUint(uint64(f), 10)}, nil
		}
	}
	b, _ := json.Marshal(f)
	return mappingKey{kind: keyNumber, text: string(b)}, nil
}

// numberKeyFromText builds a number key from a JSON number literal.
// Integers which fit in 64 bits are kept exactly.
func numberKeyFromText(s string) (mappingKey, error) {
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return mappingKey{kind: keyNumber, text: strconv.FormatInt(i, 10)}, nil
	}
	if u, err := strconv.ParseUint(s, 10, 64); err == nil {
		return mappingKey{kind: keyNumber, text: strconv.FormatUint(u, 10)}, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return mappingKey{}, fmt.Errorf("unsupported key: %q is not a number", s)
	}
	return numberKeyFromFloat(f)
}

func timestampKey(t time.Time) mappingKey {
	return mappingKey{kind: keyTimestamp, text: t.Format(timestampLayout)}
}

// newMappingKey converts a native Golang map key into a mapping key. The
// supported types are the ones a YAML or JSON decoder produces.
func newMappingKey(k interface{}) (mappingKey, error) {
	switch k := k.(type) {
	case string:
		return stringKey(k), nil
	case nil:
		return mappingKey{kind: keyNull}, nil
	case bool:
		return mappingKey{kind: keyBool, text: strconv.FormatBool(k)}, nil
	case int:
		return mappingKey{kind: keyNumber, text: strconv.FormatInt(int64(k), 10)}, nil
	case int64:
		return mappingKey{kind: keyNumber, text: strconv.FormatInt(k, 10)}, nil
	case uint64:
		return mappingKey{kind: keyNumber, text: strconv.FormatUint(k, 10)}, nil
	case float64:
		return numberKeyFromFloat(k)
	case json.Number:
		return numberKeyFromText(string(k))
	case time.Time:
		return timestampKey(k), nil
	default:
		return mappingKey{}, fmt.Errorf("unsupported key type %T", k)
	}
}

// native returns the key as the Golang value a YAML decoder would
// produce for it.
func (k mappingKey) native() interface{} {
	switch k.kind {
	case keyNull:
		return nil
	case keyBool:
		return k.text == "true"
	case keyNumber:
		if i, err := strconv.ParseInt(k.text, 10, 64); err == nil {
			return i
		}
		if u, err := strconv.ParseUint(k.text, 10, 64); err == nil {
			return u
		}
		f, _ := strconv.ParseFloat(k.text, 64)
		return f
	case keyTimestamp:
		t, _ := time.Parse(timestampLayout, k.text)
		return t
	default:
		return k.text
	}
}

// float returns the value of a number key for ordering.
func (k mappingKey) float() float64 {
	f, _ := strconv.ParseFloat(k.text, 64)
	return f
}

// notation renders the key in the jd value notation: JSON for strings,
// numbers, booleans and null, and a tagged string for timestamps.
func (k mappingKey) notation() string {
	switch k.kind {
	case keyNull:
		return "null"
	case keyBool, keyNumber:
		return k.text
	case keyTimestamp:
		return timestampNotation(k.text)
	default:
		b, _ := json.Marshal(k.text)
		return string(b)
	}
}

func timestampNotation(text string) string {
	return timestampTag + ` "` + text + `"`
}

// node returns the key as a scalar JsonNode. Integers larger than 2^53
// lose precision because a jsonNumber is a float.
func (k mappingKey) node() JsonNode {
	switch k.kind {
	case keyNull:
		return jsonNull{}
	case keyBool:
		return jsonBool(k.text == "true")
	case keyNumber:
		return jsonNumber(k.float())
	case keyTimestamp:
		return yamlTimestamp(k.text)
	default:
		return jsonString(k.text)
	}
}

// pathElement returns the path element which selects this key. String
// keys use PathKey so paths through JSON-compatible data do not change.
func (k mappingKey) pathElement() PathElement {
	if k.kind == keyString {
		return PathKey(k.text)
	}
	return PathScalarKey{key: k}
}

func (k mappingKey) less(other mappingKey) bool {
	if k.kind != other.kind {
		return k.kind < other.kind
	}
	if k.kind == keyNumber {
		f1, f2 := k.float(), other.float()
		if f1 != f2 {
			return f1 < f2
		}
	}
	return k.text < other.text
}

// hashCode hashes string keys exactly as jsonObject does, so a mapping
// with only string keys hashes the same as the equivalent object.
func (k mappingKey) hashCode() [8]byte {
	if k.kind == keyString {
		return hash([]byte(k.text))
	}
	b := []byte{0x9C, 0x41, 0xE7, 0x2B, 0x5A, 0xD0, 0x13, byte(k.kind)} // random bytes and kind
	return hash(append(b, k.text...))
}

func sortMappingKeys(keys []mappingKey) {
	sort.Slice(keys, func(i, j int) bool {
		return keys[i].less(keys[j])
	})
}
