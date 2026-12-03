package exporters

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// node is an order-preserving JSON value.
type node struct {
	kind string // object|array|string|number|bool|null
	keys []string
	vals []*node
	str  string
	b    bool
}

// parseOrdered decodes JSON while preserving object key order.
func parseOrdered(raw string) (*node, error) {
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	n, err := decodeNode(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data after JSON value")
	}
	return n, nil
}

func decodeNode(dec *json.Decoder) (*node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			n := &node{kind: "object"}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := kt.(string)
				v, err := decodeNode(dec)
				if err != nil {
					return nil, err
				}
				n.keys = append(n.keys, key)
				n.vals = append(n.vals, v)
			}
			_, err := dec.Token()
			return n, err
		case '[':
			n := &node{kind: "array"}
			for dec.More() {
				v, err := decodeNode(dec)
				if err != nil {
					return nil, err
				}
				n.vals = append(n.vals, v)
			}
			_, err := dec.Token()
			return n, err
		}
	case string:
		return &node{kind: "string", str: t}, nil
	case json.Number:
		return &node{kind: "number", str: t.String()}, nil
	case bool:
		return &node{kind: "bool", b: t}, nil
	case nil:
		return &node{kind: "null"}, nil
	}
	return nil, errors.New("unexpected JSON token")
}

// quote renders s as a double-quoted string literal valid in JSON, JS and Python.
func quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// render prints the node with the given literal spellings for true/false/null.
func (n *node) render(b *strings.Builder, indent, unit string, t, f, null string) {
	switch n.kind {
	case "object":
		if len(n.keys) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, k := range n.keys {
			b.WriteString(indent + unit + quote(k) + ": ")
			n.vals[i].render(b, indent+unit, unit, t, f, null)
			if i < len(n.keys)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "}")
	case "array":
		if len(n.vals) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, v := range n.vals {
			b.WriteString(indent + unit)
			v.render(b, indent+unit, unit, t, f, null)
			if i < len(n.vals)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(indent + "]")
	case "string":
		b.WriteString(quote(n.str))
	case "number":
		b.WriteString(n.str)
	case "bool":
		if n.b {
			b.WriteString(t)
		} else {
			b.WriteString(f)
		}
	case "null":
		b.WriteString(null)
	}
}

func (n *node) python(indent string) string {
	var b strings.Builder
	n.render(&b, indent, "    ", "True", "False", "None")
	return b.String()
}

func (n *node) js(indent string) string {
	var b strings.Builder
	n.render(&b, indent, "  ", "true", "false", "null")
	return b.String()
}
