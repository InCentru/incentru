// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package offers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
)

// node is a value of a JSON file with the fields of its objects in the order they were written, so
// that a changed text is the only thing that changes in the file.
type node struct {
	// kind is '{', '[', '"', '0' for a number, or 'n' for true, false and null.
	kind byte
	keys []string // of an object
	kids []*node
	text string // a text as it reads, or a number, true, false or null as it is written
}

const maxDepth = 64

// parseTree reads one JSON value. A field written twice in an object is an error: a reader would
// see one of them and a program use the other.
func parseTree(raw []byte) (*node, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	n, err := readNode(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("there is more after the JSON object")
	}
	return n, nil
}

func readNode(dec *json.Decoder, depth int) (*node, error) {
	if depth > maxDepth {
		return nil, errors.New("too many levels")
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch x := tok.(type) {
	case string:
		return textNode(x), nil
	case json.Number:
		return &node{kind: '0', text: x.String()}, nil
	case bool:
		return &node{kind: 'n', text: strconv.FormatBool(x)}, nil
	case nil:
		return &node{kind: 'n', text: "null"}, nil
	case json.Delim:
		n := &node{kind: byte(x)}
		for dec.More() {
			if n.kind == '{' {
				k, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := k.(string)
				if slices.Contains(n.keys, key) {
					return nil, fmt.Errorf("the field %q is written twice", key)
				}
				n.keys = append(n.keys, key)
			}
			kid, err := readNode(dec, depth+1)
			if err != nil {
				return nil, err
			}
			n.kids = append(n.kids, kid)
		}
		_, err := dec.Token() // the end
		return n, err
	}
	return nil, errors.New("not JSON")
}

func textNode(s string) *node { return &node{kind: '"', text: s} }

// treeOf is v as a tree.
func treeOf(v any) (*node, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return parseTree(raw)
}

// object is an object of the given fields, a name and a value in turn.
func object(fields ...any) *node {
	n := &node{kind: '{'}
	for i := 0; i+1 < len(fields); i += 2 {
		n.set(fields[i].(string), fields[i+1].(*node))
	}
	return n
}

// get is the value at path, fields by name and items by number, or nil.
func (n *node) get(path ...string) *node {
	for _, p := range path {
		if n == nil {
			return nil
		}
		i := -1
		switch n.kind {
		case '{':
			i = slices.Index(n.keys, p)
		case '[':
			if at, err := strconv.Atoi(p); err == nil && at >= 0 && at < len(n.kids) {
				i = at
			}
		}
		if i < 0 {
			return nil
		}
		n = n.kids[i]
	}
	return n
}

// set gives the object's field key the value v.
func (n *node) set(key string, v *node) {
	if i := slices.Index(n.keys, key); i >= 0 {
		n.kids[i] = v
		return
	}
	n.keys, n.kids = append(n.keys, key), append(n.kids, v)
}

// setFirst is set for a field that goes before the others when it is new.
func (n *node) setFirst(key string, v *node) {
	if slices.Contains(n.keys, key) {
		n.set(key, v)
		return
	}
	n.keys, n.kids = slices.Insert(n.keys, 0, key), slices.Insert(n.kids, 0, v)
}

func (n *node) drop(key string) {
	if i := slices.Index(n.keys, key); i >= 0 {
		n.keys, n.kids = slices.Delete(n.keys, i, i+1), slices.Delete(n.kids, i, i+1)
	}
}

// walk visits every value under n, each before what is in it. visit gets the path to it.
func (n *node) walk(path []string, visit func(path []string, n *node)) {
	visit(path, n)
	for i, kid := range n.kids {
		name := strconv.Itoa(i)
		if n.kind == '{' {
			name = n.keys[i]
		}
		kid.walk(append(slices.Clip(path), name), visit)
	}
}

// raw is the tree as JSON, two spaces for each level.
func (n *node) raw() []byte {
	var b bytes.Buffer
	n.write(&b, "")
	return b.Bytes()
}

func (n *node) write(b *bytes.Buffer, indent string) {
	switch n.kind {
	case '"':
		writeText(b, n.text)
	case '{', '[':
		end := map[byte]byte{'{': '}', '[': ']'}[n.kind]
		b.WriteByte(n.kind)
		for i, kid := range n.kids {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString("\n" + indent + "  ")
			if n.kind == '{' {
				writeText(b, n.keys[i])
				b.WriteString(": ")
			}
			kid.write(b, indent+"  ")
		}
		if len(n.kids) > 0 {
			b.WriteString("\n" + indent)
		}
		b.WriteByte(end)
	default:
		b.WriteString(n.text)
	}
}

func writeText(b *bytes.Buffer, s string) {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	b.Truncate(b.Len() - 1) // the line break Encode ends with
}
