# YAML Extension

The structural format is defined over JSON values. YAML has values which JSON
does not: a mapping can have a key which is not a string, and a scalar can be
a timestamp. This document extends the format to those values.

The extension is optional. An implementation which only reads JSON does not
need it and never produces it. An implementation which reads YAML documents
with these values MUST either implement this extension or reject the document.
It MUST NOT convert the keys to strings, because the patched document would
not have the keys the original had.

## Compatibility

- Every diff which is valid without the extension has the same meaning with
  it.
- A diff of documents which have only string keys and no timestamps is the
  same with and without the extension.
- A diff which uses the extension is rejected by an implementation without
  it. It is never applied with a different meaning.

## Document Model

An **object** is a set of pairs. With the extension the key of a pair is a
scalar of one of these kinds:

| Kind | Examples in YAML |
|------|------------------|
| null | `null`, `~` |
| boolean | `true`, `false` |
| number | `100001`, `-1`, `1.5`, `0x10` |
| string | `name`, `"100001"` |
| timestamp | `2026-04-05`, `2001-12-14T21:59:43.1-05:00` |

Keys of different kinds are different keys. The number `1` and the string
`"1"` are different keys of the same object.

Keys of the same kind are the same key when they are equal:

- Numbers are equal by value. `1`, `1.0` and `0x1` are the same key. An object
  with two keys which are the same number is invalid and MUST be rejected. An
  integer key which fits in 64 bits MUST be kept exactly.
- Timestamps are equal when they are the same instant with the same UTC
  offset.
- A number key which is not finite (`.inf`, `.nan`) is not supported and MUST
  be rejected.

A key which is a collection (a sequence or a mapping) is not supported.

A **timestamp** is also a value. It equals only a timestamp for the same
instant with the same UTC offset. It is never equal to a string.

Precision does not apply to keys.

## Path Element

A pair with a string key is selected by a string path element, as before. A
pair with any other key is selected by a **scalar key**: an array holding the
key.

```abnf
PathElement =/ ScalarKey
ScalarKey   = "[" (JsonNumber / JsonBool / JsonNull / Timestamp) "]"
Timestamp   = %s"!!timestamp" SP DQUOTE Rfc3339 DQUOTE
```

`Rfc3339` is a `date-time` of RFC 3339 with an upper case `T` and with `Z` for
a zero offset.

Examples:

```
@ ["projectSettingHashMap",[100001],"name"]
@ ["flags",[true]]
@ [[null]]
@ [[1.5]]
@ [[!!timestamp "2026-04-05T00:00:00Z"]]
```

The path element types are then:

| Path element | Selects |
|--------------|---------|
| `"1"` | the pair of an object with the string key `"1"` |
| `1` | the element of an array at index 1 |
| `[1]` | the pair of an object with the number key `1` |
| `{}`, `{"id":"x"}` | a set, or an object in a set |
| `[]`, `[{}]`, `[{"id":"x"}]` | a multiset, or an object in a multiset |

A scalar key never holds a string. `[["a"]]` is not a valid path.

A number in a scalar key is written without a fraction or exponent when it is
an integer which fits in 64 bits.

The `keys` option names keys with strings. An object in a set is identified
by its string keys only.

## Values

A value line (`-`, `+` or context) holds a JSON value. A value which has an
object with a non-string key, or a timestamp, cannot be written in JSON. Such
a value is written in JSON with two additions:

```abnf
Value  = JsonString / JsonNumber / JsonBool / JsonNull / Timestamp / Array / Object
Array  = "[" [Value *("," Value)] "]"
Object = "{" [Member *("," Member)] "}"
Member = Key ":" Value
Key    = JsonString / JsonNumber / JsonBool / JsonNull / Timestamp
```

- The key of an object member can be any scalar. A key which is not a string
  is written bare.
- A timestamp is written as `!!timestamp` followed by a string.

Examples:

```
+ {100001:{"alert":true,"name":"hello"}}
+ {null:1,true:2,1.5:3,"s":4}
- !!timestamp "2026-04-05T00:00:00Z"
```

An implementation MUST write JSON when the value can be written in JSON. The
additions are only for values which cannot. An object with a repeated key is
invalid and MUST be rejected when it is read.

Members are written in this order of keys: null, `false`, `true`, numbers by
value, strings, timestamps.

## Diff

Two objects are compared pair by pair as before. A key which is in one object
and not the other is a removal or an addition at the path of that key. Events
for one object are produced in the order of keys given above.

```yaml
# a
m:
  100001:
    name: hello
# b
m:
  100001:
    name: world
  100002: {}
```

```
@ ["m",[100001],"name"]
- "hello"
+ "world"
@ ["m",[100002]]
+ {}
```

## Patch

A scalar key in a path selects or creates a pair with that key. The patched
document has a key of the same kind as the path element. Applying
`@ ["m",[100001]]` never creates the string key `"100001"`.

## Other Formats

JSON cannot represent these values and neither can the formats built on it.
An implementation MUST report an error, and MUST NOT convert a key or a
timestamp to a string, when it is asked to:

- write a document which has these values as JSON
- write a diff which has a scalar key as a JSON Patch (RFC 6902), because
  JSON Pointer only addresses string keys
- write a diff which has these values as a JSON Patch or a JSON Merge Patch
  (RFC 7386)

Comparing a YAML document with a JSON document is defined by the document
model: the YAML key `100001` and the JSON key `"100001"` are different keys.
