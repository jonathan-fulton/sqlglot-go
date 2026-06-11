package exp

import (
	"encoding/json"
	"fmt"
)

// Serde keys, mirroring Python sqlglot/serde.py.
const (
	serdeIndex    = "i"
	serdeArgKey   = "k"
	serdeIsArray  = "a"
	serdeClass    = "c"
	serdeType     = "t"
	serdeComments = "o"
	serdeMeta     = "m"
	serdeValue    = "v"
	serdeDataType = "DataType.Type"
)

type dumpStackVal struct {
	node    any
	index   int // -1 = none
	argKey  string
	hasKey  bool
	isArray bool
}

// Dump serializes an expression into the JSON-compatible payload list format
// of Python serde.dump.
func Dump(expression *Expression) []map[string]any {
	i := 0
	var payloads []map[string]any
	stack := []dumpStackVal{{node: expression, index: -1}}

	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		payload := map[string]any{}
		if top.index >= 0 {
			payload[serdeIndex] = top.index
		}
		if top.hasKey {
			payload[serdeArgKey] = top.argKey
		}
		if top.isArray {
			payload[serdeIsArray] = true
		}
		payloads = append(payloads, payload)

		switch node := top.node.(type) {
		case *Expression:
			payload[serdeClass] = serdeClasses[node.kind]

			// Python dumps node.type (the property), which falls back to
			// args["to"] for cast nodes; mirror that via Type().
			if typ := node.Type(); typ != nil && typ != node {
				payload[serdeType] = Dump(typ)
			}
			if len(node.comments) > 0 {
				payload[serdeComments] = node.comments
			}
			if node.meta != nil {
				payload[serdeMeta] = node.meta
			}
			for k := len(node.argKeys) - 1; k >= 0; k-- {
				key := node.argKeys[k]
				switch vs := node.args[key].(type) {
				case []any:
					for j := len(vs) - 1; j >= 0; j-- {
						stack = append(stack, dumpStackVal{
							node: vs[j], index: i, argKey: key, hasKey: true, isArray: true,
						})
					}
				case nil:
				default:
					stack = append(stack, dumpStackVal{
						node: vs, index: i, argKey: key, hasKey: true,
					})
				}
			}
		case DType:
			payload[serdeClass] = serdeDataType
			payload[serdeValue] = string(node)
		default:
			payload[serdeValue] = node
		}

		i++
	}

	return payloads
}

// DumpJSON serializes an expression to serde JSON bytes.
func DumpJSON(expression *Expression) ([]byte, error) {
	return json.Marshal(Dump(expression))
}

// Load deserializes a payload list produced by Dump (or Python serde.dump).
// It returns either *Expression, DType, or nil.
func Load(payloads []map[string]any) (any, error) {
	if len(payloads) == 0 {
		return nil, nil
	}

	root, err := loadOne(payloads[0])
	if err != nil {
		return nil, err
	}
	nodes := []any{root}

	for _, payload := range payloads[1:] {
		var node any
		if _, ok := payload[serdeClass]; ok {
			loaded, err := loadOne(payload)
			if err != nil {
				return nil, err
			}
			node = loaded
		} else {
			node = payload[serdeValue]
		}

		nodes = append(nodes, node)

		idx, err := asInt(payload[serdeIndex])
		if err != nil {
			return nil, fmt.Errorf("serde: bad index: %w", err)
		}
		if idx < 0 || idx >= len(nodes) {
			return nil, fmt.Errorf("serde: index %d out of range", idx)
		}
		parent, ok := nodes[idx].(*Expression)
		if !ok {
			return nil, fmt.Errorf("serde: parent at %d is not an expression", idx)
		}
		argKey, _ := payload[serdeArgKey].(string)

		if isArray, _ := payload[serdeIsArray].(bool); isArray {
			parent.Append(argKey, node)
		} else {
			parent.Set(argKey, node)
		}
	}

	return root, nil
}

// LoadJSON deserializes serde JSON bytes.
func LoadJSON(data []byte) (any, error) {
	var payloads []map[string]any
	if err := unmarshalUseNumber(data, &payloads); err != nil {
		return nil, err
	}
	return Load(payloads)
}

func loadOne(payload map[string]any) (any, error) {
	className, _ := payload[serdeClass].(string)

	if className == serdeDataType {
		value, _ := payload[serdeValue].(string)
		return DType(value), nil
	}

	kind, ok := kindBySerdeClass[className]
	if !ok {
		return nil, fmt.Errorf("serde: unknown class %q", className)
	}
	expression := New(kind)

	if rawType, ok := payload[serdeType]; ok {
		typePayloads, err := toPayloadList(rawType)
		if err != nil {
			return nil, err
		}
		loaded, err := Load(typePayloads)
		if err != nil {
			return nil, err
		}
		if typeExpr, ok := loaded.(*Expression); ok {
			expression.SetType(typeExpr)
		}
	}
	if rawComments, ok := payload[serdeComments]; ok {
		if list, ok := rawComments.([]any); ok {
			comments := make([]string, 0, len(list))
			for _, c := range list {
				if s, ok := c.(string); ok {
					comments = append(comments, s)
				}
			}
			expression.SetComments(comments)
		}
	}
	if rawMeta, ok := payload[serdeMeta]; ok {
		if m, ok := rawMeta.(map[string]any); ok {
			expression.SetRawMeta(m)
		}
	}
	return expression, nil
}

func toPayloadList(raw any) ([]map[string]any, error) {
	switch v := raw.(type) {
	case []map[string]any:
		return v, nil
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("serde: bad nested payload %T", item)
			}
			out = append(out, m)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("serde: bad payload list %T", raw)
	}
}

func asInt(v any) (int, error) {
	switch n := v.(type) {
	case int:
		return n, nil
	case int64:
		return int(n), nil
	case float64:
		return int(n), nil
	case json.Number:
		i, err := n.Int64()
		return int(i), err
	default:
		return 0, fmt.Errorf("not a number: %T", v)
	}
}
