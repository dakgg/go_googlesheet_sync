package main

import (
	"fmt"
	"strconv"
	"strings"
)

// Column mirrors the Column class in libs/flat_buffer.js.
type Column struct {
	Real      string // original column header (trimmed)
	Name      string // normalized: underscores removed, first letter upper
	Desc      string
	Type      string // int | long | float | double | string
	IsArray   bool
	Localized bool

	srcIndex int // column index in the raw header row
}

// newColumn parses a header name + type cell, replicating Column.convertTo.
func newColumn(name, typ, desc string, srcIndex int) (*Column, error) {
	c := &Column{
		Real:     strings.TrimSpace(name),
		Desc:     strings.ReplaceAll(desc, "\n", " "),
		srcIndex: srcIndex,
	}
	c.Name = c.Real

	if err := c.convertTo(typ); err != nil {
		return nil, err
	}

	c.Name = strings.ReplaceAll(c.Name, "_", "")
	c.Name = upperFirst(c.Name)
	return c, nil
}

func (c *Column) convertTo(typ string) error {
	t := strings.ToLower(strings.TrimSpace(typ))
	switch t {
	case "int", "string", "float", "double", "long":
		c.Type = t
	case "localizestring":
		c.Localized = true
		c.Type = "string"
	default:
		if !strings.HasPrefix(t, "array") {
			return fmt.Errorf("name:%s, type:%s, ex:invalid_type", c.Name, typ)
		}
		c.IsArray = true
		inner := strings.TrimSuffix(strings.TrimPrefix(t, "array<"), ">")
		c.Type = inner
		if inner == "localizestring" {
			c.Type = "string"
			c.Localized = true
		}
	}
	return nil
}

// Sheet mirrors the Sheet class: parsed columns plus typed data rows.
type Sheet struct {
	Name string
	Cols []*Column
	Rows []map[string]any
}

// errEmptySheet signals a sheet without enough rows to parse (the JS '__empty').
type errEmptySheet struct{ name string }

func (e errEmptySheet) Error() string { return "empty sheet: " + e.name }

// newSheet parses raw cell values (row0=names, row1=types, row2=descs,
// row3+=data) into a typed Sheet.
func newSheet(name string, raw [][]string) (*Sheet, error) {
	// Need names, types, descs and at least one data row.
	if len(raw) < 4 {
		return nil, errEmptySheet{name}
	}

	s := &Sheet{Name: name}
	if err := s.buildCols(raw[0], raw[1], raw[2]); err != nil {
		return nil, err
	}
	if len(s.Cols) == 0 {
		return nil, errEmptySheet{name}
	}

	firstIdx := s.Cols[0].srcIndex
	for _, row := range raw[3:] {
		first := strings.TrimSpace(cellAt(row, firstIdx))
		if first == "" || strings.EqualFold(first, "eof") {
			break
		}

		out := map[string]any{}
		for _, col := range s.Cols {
			cell := cellAt(row, col.srcIndex)
			if col.IsArray {
				// An inline "[a,b,c]" literal expands into elements.
				out[col.Name] = toArrayValues(col.Type, cell)
			} else {
				out[col.Name] = toValue(col.Type, cell)
			}
		}
		s.Rows = append(s.Rows, out)
	}
	return s, nil
}

func (s *Sheet) buildCols(names, types, descs []string) error {
	for i, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		col, err := newColumn(name, cellAt(types, i), cellAt(descs, i), i)
		if err != nil {
			return err
		}
		s.Cols = append(s.Cols, col)
	}
	return nil
}

// toValue mirrors Sheet.toValue: numeric coercion with comma stripping.
func toValue(typ, raw string) any {
	switch typ {
	case "int", "long":
		n, err := strconv.ParseInt(strings.ReplaceAll(strings.TrimSpace(raw), ",", ""), 10, 64)
		if err != nil {
			return int64(0)
		}
		return n
	case "float", "double":
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(raw), ",", ""), 64)
		if err != nil {
			return float64(0)
		}
		return f
	default: // string
		return raw
	}
}

// toArrayValues turns one array cell into its element values. An inline
// "[a, b, c]" literal is split on commas; any other non-empty cell yields a
// single element. Empty elements (e.g. a trailing comma) are skipped.
func toArrayValues(typ, cell string) []any {
	cell = strings.TrimSpace(cell)
	if !strings.HasPrefix(cell, "[") || !strings.HasSuffix(cell, "]") {
		return []any{toValue(typ, cell)}
	}

	inner := strings.TrimSpace(cell[1 : len(cell)-1])
	if inner == "" {
		return nil
	}
	parts := strings.Split(inner, ",")
	out := make([]any, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, toValue(typ, p))
	}
	return out
}

func cellAt(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return row[i]
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
