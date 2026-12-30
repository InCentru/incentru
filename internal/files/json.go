// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

package files

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/InCentru/incentru/internal/masking"
)

// maxDepth is how deep the values of a JSON file may be nested for each to get a column.
const maxDepth = 6

var errJSON = &InputError{"The file can't be read as JSON. Give a list of objects, an object with one list of objects in it, or one object a line."}

// json reads a list of objects, an object that holds one such list, or an object on each line. It
// reads an object at a time.
func (w *writer) json(ctx context.Context, name string, b *bufio.Reader) error {
	w.start(name)
	w.sheet().NoHeader = false
	in := jsonRows{ctx: ctx, w: w, at: map[string]int{}}
	perLine := objectPerLine(b)
	dec := json.NewDecoder(b)
	var err error
	if perLine {
		for dec.More() && err == nil {
			err = in.object(dec)
		}
	} else if err = in.find(dec, 0); err == nil {
		if _, more := dec.Token(); !errors.Is(more, io.EOF) {
			err = errJSON
		}
	}
	var said *InputError
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &said):
		return said
	case err != nil && in.failed: // the rows could not be kept
		return err
	case err != nil:
		return errJSON // a decoder's own words can hold a piece of the file
	}
	return w.end()
}

// objectPerLine says the first line is a whole object and another line follows.
func objectPerLine(b *bufio.Reader) bool {
	head, _ := b.Peek(b.Size())
	head = bytes.TrimLeft(head, " \t\r\n")
	line, rest, ok := bytes.Cut(head, []byte("\n"))
	return ok && len(bytes.TrimSpace(rest)) > 0 && bytes.HasPrefix(line, []byte("{")) && json.Valid(line)
}

type jsonRows struct {
	ctx    context.Context
	w      *writer
	at     map[string]int
	n      int
	found  bool // the list of objects was read
	failed bool
}

// find reads a value and takes the rows of the one list of objects in it.
func (j *jsonRows) find(dec *json.Decoder, depth int) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	switch tok {
	case json.Delim('{'):
		for dec.More() {
			if _, err := dec.Token(); err != nil { // the key
				return err
			}
			if err := j.find(dec, depth+1); err != nil {
				return err
			}
		}
		_, err = dec.Token()
	case json.Delim('['):
		took := false
		for dec.More() {
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return err
			}
			if !bytes.HasPrefix(raw, []byte("{")) {
				if took || depth == 0 {
					return errJSON
				}
				continue
			}
			if j.found && !took {
				return refuse("The file holds several lists. Give a file with one list of objects.")
			}
			took, j.found = true, true
			if err := j.row(raw); err != nil {
				return err
			}
		}
		_, err = dec.Token()
	default:
		if depth == 0 {
			return errJSON
		}
	}
	return err
}

func (j *jsonRows) object(dec *json.Decoder) error {
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	if !bytes.HasPrefix(raw, []byte("{")) {
		return errJSON
	}
	return j.row(raw)
}

func (j *jsonRows) row(raw json.RawMessage) error {
	if err := j.ctx.Err(); err != nil {
		return err
	}
	j.n++
	cells := make([]string, len(j.w.sheet().Columns))
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	err := j.flat(dec, "", "", 0, func(path, name, value string) error {
		i, ok := j.at[path]
		if !ok {
			var err error
			if i, err = j.w.column(name); err != nil {
				return err
			}
			j.at[path] = i
		}
		for len(cells) <= i {
			cells = append(cells, "")
		}
		cells[i] = strings.TrimSpace(value)
		return nil
	})
	if err != nil {
		return err
	}
	if err := j.w.row(Row{N: j.n, Cells: cells}); err != nil {
		j.failed = true
		return err
	}
	return nil
}

// flat gives each value of an object with the keys that lead to it, joined with dots, and the same for
// the name of its column. There, a key that is somebody's address or number is only an "entry".
func (j *jsonRows) flat(dec *json.Decoder, path, prefix string, depth int, put func(path, name, value string) error) error {
	if _, err := dec.Token(); err != nil { // the brace
		return err
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		at, name := path+key, prefix+key
		if masking.Detect(key) != "" {
			name = prefix + "entry"
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		if bytes.HasPrefix(raw, []byte("{")) && depth < maxDepth {
			in := json.NewDecoder(bytes.NewReader(raw))
			in.UseNumber()
			if err := j.flat(in, at+".", name+".", depth+1, put); err != nil {
				return err
			}
			continue
		}
		if err := put(at, name, jsonText(raw)); err != nil {
			return err
		}
	}
	_, err := dec.Token()
	return err
}

// jsonText is a value as a cell of a spreadsheet would hold it.
func jsonText(raw json.RawMessage) string {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&v) != nil || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, y := range x {
			switch y := y.(type) {
			case string:
				parts = append(parts, y)
			case json.Number:
				parts = append(parts, y.String())
			default:
				return string(raw)
			}
		}
		return strings.Join(parts, ", ")
	}
	return string(raw)
}
