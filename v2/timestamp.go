package jd

import (
	"fmt"
	"time"
)

const timestampTag = "!!timestamp"

// yamlTimestamp is a YAML timestamp scalar. JSON has no such type. The
// value is the canonical text of the instant (see timestampLayout) so
// that it is comparable and can be used in a mapping key.
type yamlTimestamp string

var _ JsonNode = yamlTimestamp("")

func newYamlTimestamp(t time.Time) yamlTimestamp {
	return yamlTimestamp(t.Format(timestampLayout))
}

func (t yamlTimestamp) Json(_ ...Option) string {
	return renderJson(t.raw())
}

func (t yamlTimestamp) MarshalJSON() ([]byte, error) {
	return rawTimestamp(t).MarshalJSON()
}

func (t yamlTimestamp) Yaml(_ ...Option) string {
	return renderYaml(t.raw())
}

func (t yamlTimestamp) raw() interface{} {
	return rawTimestamp(t)
}

func (t1 yamlTimestamp) Equals(n JsonNode, _ ...Option) bool {
	return t1.equals(n, nil)
}

func (t1 yamlTimestamp) equals(n JsonNode, _ *options) bool {
	t2, ok := n.(yamlTimestamp)
	if !ok {
		return false
	}
	return t1 == t2
}

func (t yamlTimestamp) hashCode(_ *options) [8]byte {
	b := []byte{0x3E, 0xB7, 0x64, 0x0C, 0xF1, 0x88, 0x2D, 0x59} // random bytes
	return hash(append(b, t...))
}

func (t yamlTimestamp) Diff(n JsonNode, opts ...Option) Diff {
	o := refine(newOptions(opts), nil)
	return t.diff(n, make(Path, 0), o, getPatchStrategy(o))
}

func (t yamlTimestamp) diff(
	n JsonNode,
	path Path,
	opts *options,
	strategy patchStrategy,
) Diff {
	events := generateSimpleEvents(t, n, opts)
	processor := newSimpleDiffProcessor(path, opts, strategy)
	return processor.ProcessEvents(events)
}

func (t yamlTimestamp) Patch(d Diff) (JsonNode, error) {
	return patchAll(t, d)
}

func (t yamlTimestamp) patch(
	pathBehind, pathAhead Path,
	before, oldValues, newValues, after []JsonNode,
	strategy patchStrategy,
) (JsonNode, error) {
	return patch(t, pathBehind, pathAhead, before, oldValues, newValues, after, strategy)
}

// rawTimestamp is the raw form of a timestamp. It refuses to render as
// JSON, which would silently turn it into a string, and renders as a
// YAML timestamp.
type rawTimestamp string

func (t rawTimestamp) MarshalJSON() ([]byte, error) {
	return nil, errNotJSON{fmt.Sprintf("timestamp %v cannot be represented in JSON", string(t))}
}

func (t rawTimestamp) MarshalYAML() (interface{}, error) {
	return time.Parse(timestampLayout, string(t))
}
