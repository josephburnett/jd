# YAML data model

This is the design for issues #83 and #130: jd rejects YAML which has a
mapping key that is not a string (`unsupported key type int`). It follows
the notes in [v2.md](v2.md) ("How should YAML map to JSON?") and says where
it departs from them.

## Problem

jd converted everything to JSON types internally. A YAML mapping can have any
node as a key, so documents like these could not be read at all:

```yaml
projectSettingHashMap:
  100001:          # integer key (#130)
    name: hello
responses:
  true: yes        # boolean key (#83)
  2026-04-05: x    # timestamp key
```

A timestamp value (`when: 2026-04-05`) failed the same way with `unsupported
type time.Time`.

Turning the keys into strings would read these files but `jd -yaml -p` would
write `"100001":` where the input had `100001:`, which is a different YAML
document, and `1` and `"1"` would collide.

## Model

The internal model is now the YAML data model restricted to scalar keys. JSON
is the subset of it where every key is a string and there are no timestamps.

| Node | Go type | Notes |
|---|---|---|
| object with string keys | `jsonObject` | unchanged |
| object with any scalar keys | `yamlMapping` | new |
| timestamp | `yamlTimestamp` | new |
| everything else | unchanged | |

A key (`mappingKey`) is a kind and a canonical text. The kinds are null,
boolean, number, string and timestamp.

`jsonObject` and `yamlMapping` are one kind of container. They are equal when
they have the same pairs, they diff recursively against each other, and a
mapping with only string keys hashes, renders, diffs and patches exactly as
the object does (`TestMappingMatchesObject` checks this over the fuzz corpus
and every kind of option).

### Why two Go types

`jsonObject` is `map[string]JsonNode` and the existing tests build and index it
directly. All existing tests must pass unchanged, so its definition cannot
change. Keeping it also means the code path for JSON documents is the code
which was there before. Nothing read from JSON ever creates a `yamlMapping`.
The new type is only reached from a YAML document with a non-string key, from
a diff which names one, or from `NewJsonNode` with such a map.

### Why not `yaml.Node`

"Operate on YAML types" could also mean storing `*yaml.Node` in every node.
This change does not:

- `yaml.Node` is a syntax tree: styles, anchors, aliases, comments and
  unresolved tags. Diffing needs values with equality and hashing. Every
  operation would resolve the node first, which is the typed model again.
- JSON input must keep going through `encoding/json` to keep its exact
  behavior and error messages (duplicate keys, number syntax, error text).
- The public API builds nodes from Go values (`NewJsonNode`), not from text.

What this change does take from `yaml.Node`: the YAML reader parses to nodes to
find keys which the decoder would merge, so those errors have line numbers,
and mappings with non-string keys are written by building `yaml.Node`s so the
order and the key types are exact. Preserving comments and reporting
line/column for all errors would mean carrying the node (or its position)
alongside each value. That is additive on top of this model and is not done
here.

## Decisions

### Number keys are numbers

jd treats `1` and `1.0` as the same number everywhere, so they are the same
key. A YAML mapping with both is rejected as a duplicate, with both line
numbers. The alternative is to follow YAML tags (`!!int 1` and `!!float 1.0`
are different keys), which would make keys behave differently from values and
would need a way to tell `[1]` from `[1.0]` in a path.

Whole numbers which fit in 64 bits are exact. Values are still float64 as
before, but IDs are the main reason to have integer keys, so a key keeps every
digit: in the document, in a rendered diff, and when a diff is read. A whole
number float (`1e3`, `1.0`) is written back as an integer (`1000`, `1`), the
same normalization values already get.

`.nan` and `.inf` keys are rejected.

### Timestamps

yaml.v3 resolves unquoted timestamps even though YAML 1.2's core schema does
not have them. A timestamp is kept as a timestamp (key or value) and written
back as one. It is stored as the instant in RFC 3339 form, which is how
yaml.v3 writes a `time.Time`, so `2026-04-05` is written back as
`2026-04-05T00:00:00Z`. Same instant, same type, different spelling. Two keys
for the same instant with the same offset are duplicates.

The alternative was to treat them as strings (YAML 1.2 core). That loses the
type for YAML 1.1 consumers: the key would be written back quoted.

### Path element: `[key]`

A non-string key is written as an array holding the key:

```
@ ["projectSettingHashMap",[100001],"name"]
@ ["responses",[true]]
@ [[null]]
@ [[!!timestamp "2026-04-05T00:00:00Z"]]
```

This is the form in the v2.md reference list ("Object with non-string key:
`[true]`"). v2.md also writes `[[true]]` in one example. The single array is
shorter and does not overlap anything.

Why it cannot collide with an existing diff: an array path element was only
valid with length 0 (`[]`, multiset) or with one object inside (`[{}]`,
`[{"id":1}]`, multiset keys). An array holding one number, boolean or null
was an error ("multiset keys must be an object"). So no diff which was valid
before changes meaning, and an older jd rejects a diff which uses the new
element instead of misapplying it.

A bare number stays an array index and a string stays a string key, which is
the property from #61: the type of every path element says what container it
addresses. A patch can still tell `["a","0"]` (object), `["a",0]` (array) and
`["a",[0]]` (mapping with integer key) apart when it has to create the
container.

A string key is never written in the array form. `["a"]` is a string key and
`[["a"]]` is still an error.

The library type is `PathScalarKey`, next to `PathKey`. It is the only
addition to the public API.

The `[true,"foo"]` and `[[true,"foo"]]` forms in v2.md (set keys which are not
strings) are not implemented. The `keys` option names keys with strings, so a
mapping in a set is identified by its string keys only.

### Value notation

Values in a diff are JSON. A value which contains a mapping with a non-string
key or a timestamp cannot be written in JSON, and v2.md's "list of pairs"
form is not distinguishable from an array without metadata, which a value
nested in a list or set does not have. So the value lines accept JSON plus
two extensions:

```
+ {100001:{"name":"hello"},true:1,null:2}
+ !!timestamp "2026-04-05T00:00:00Z"
```

A key is written bare when it is not a string. Every JSON text means what it
meant before, and the notation is only written when JSON cannot say it, so
diffs of JSON-compatible data are byte for byte the same. A line is read as
JSON first. Only if that fails is it read as notation, and if that fails too
the error is the JSON error as before.

### Mixed JSON and YAML

Nothing is coerced.

- A YAML integer key `100001` and a JSON string key `"100001"` are different
  keys. Diffing the two documents removes one and adds the other.
- JSON output cannot represent these values. The command line reports an
  error for `-t yaml2json`, for `-p` without `-yaml` when the result has such
  a value, and for `-f patch` and `-f merge` (RFC 6902 and RFC 7386 are JSON).
  `RenderPatch` and `RenderMerge` return the error.
- `JsonNode.Json()` cannot return an error. For such a node it returns the
  value notation, which is deliberately not valid JSON so a JSON parser fails
  loudly. `json.Marshal(node)` returns an error and is the strict way to get
  JSON from the library.
- Applying a diff with a `[key]` element to a JSON object works and makes it
  a mapping. Writing the result as JSON is then the error above.

### Never dropping a pair

- yaml.v3 decodes a mapping with non-string keys into a Go map, where `0x10`
  and `16` silently become one entry. The reader now parses such documents to
  nodes as well and rejects keys which are the same key:
  `yaml: line 2: mapping key "16" is the same key as "0x10" at line 1`.
- `NewJsonNode` rejects a Go map with two keys which are the same key
  (`1` and `1.0`, `int64(1)` and `uint64(1)`).
- The notation rejects an object with a repeated key.
- A patch through a set element used to rely on the object being changed in
  place. An object which gains its first non-string key becomes a new node,
  so the set now stores the patched node.

yaml.v3 itself rejects `1: a` next to `"1": b` ("mapping key already
defined") because it compares the text of the keys. They are different keys
in this model but the document cannot be read. jd can write such a document
(after a patch adds one of the keys) and then not read it back.

## Compatibility

- Public API: one new exported type, `PathScalarKey`. Nothing removed or
  changed.
- `NewJsonNode(map[interface{}]interface{}{42: "value"})` was an error and now
  succeeds. `v2/node_test.go` pinned the error and was changed to pin the new
  behavior. This is the only existing test which changed.
- `ReadYamlString` on a document without non-string keys runs the same code
  as before.
- `v2/internal/compat` runs an old and a new binary over a corpus and compares
  output, errors and exit codes. `make compat OLD=/path/to/old/jd` runs it.

## Not done

- Comments, key order, quoting and number spelling are not preserved. They
  were not before.
- A timestamp is not written back with its original spelling.
- The `keys` option cannot name a non-string key.
- JSON Pointer has no form for a non-string key so RFC 6902 output is an error.
- `1: a` next to `"1": b` in one mapping cannot be read (yaml.v3).
- v1 (`/lib`) is unchanged and still rejects these documents.
