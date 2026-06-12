package main

import (
	"strings"
)

// toCsv converts sheet rows to CSV text, matching the C# sync behavior:
//   - Row 0 is the header; columns with empty or '#'-prefixed names are skipped.
//   - Data rows where the first cell is empty or starts with '#' are skipped.
//   - Returns empty string if the sheet has no usable header columns.
func toCsv(data [][]string) string {
	if len(data) == 0 {
		return ""
	}

	// Collect valid column indices from the header row.
	type col struct {
		index int
		name  string
	}
	var cols []col
	for i, h := range data[0] {
		if h == "" || strings.HasPrefix(h, "#") {
			continue
		}
		cols = append(cols, col{i, h})
	}
	if len(cols) == 0 {
		return ""
	}

	var sb strings.Builder

	// Header line.
	for i, c := range cols {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(escapeCsv(c.name))
	}
	sb.WriteByte('\n')

	// Data lines; skip comment/blank rows.
	for _, row := range data[1:] {
		first := ""
		if len(row) > 0 {
			first = row[0]
		}
		if first == "" || strings.HasPrefix(first, "#") {
			continue
		}

		for i, c := range cols {
			if i > 0 {
				sb.WriteByte(',')
			}
			val := ""
			if c.index < len(row) {
				val = row[c.index]
			}
			sb.WriteString(escapeCsv(val))
		}
		sb.WriteByte('\n')
	}

	return sb.String()
}

func escapeCsv(s string) string {
	if strings.ContainsAny(s, ",\"\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}
