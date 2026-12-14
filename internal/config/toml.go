package config

import (
	"fmt"
	"strconv"
	"strings"
)

// value is one parsed TOML value: a string, an int64, a bool or a []string.
type value any

// parseTOML reads the small TOML subset kiu needs: comments, [table] headers,
// and key = value pairs where value is a basic string, an integer, a boolean or a
// single-line array of strings. Keys are returned as "table.key" (or "key" at the
// top level). Anything else is an error that names the line.
func parseTOML(src string) (map[string]value, error) {
	out := map[string]value{}
	table := ""
	for i, raw := range strings.Split(src, "\n") {
		n := i + 1
		line := strings.TrimSpace(stripComment(raw))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") || strings.HasPrefix(line, "[[") {
				return nil, fmt.Errorf("line %d: invalid table header", n)
			}
			table = strings.TrimSpace(line[1 : len(line)-1])
			if !isBareKey(table) {
				return nil, fmt.Errorf("line %d: invalid table name %q", n, table)
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected key = value", n)
		}
		k = strings.TrimSpace(k)
		if !isBareKey(k) {
			return nil, fmt.Errorf("line %d: invalid key %q", n, k)
		}
		if table != "" {
			k = table + "." + k
		}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("line %d: duplicate key %q", n, k)
		}
		val, err := parseValue(strings.TrimSpace(v))
		if err != nil {
			return nil, fmt.Errorf("line %d: %s: %w", n, k, err)
		}
		out[k] = val
	}
	return out, nil
}

func isBareKey(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r == '_' || r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// stripComment removes a # comment that is not inside a string.
func stripComment(line string) string {
	in, esc := false, false
	for i, r := range line {
		switch {
		case esc:
			esc = false
		case in && r == '\\':
			esc = true
		case r == '"':
			in = !in
		case r == '#' && !in:
			return line[:i]
		}
	}
	return line
}

func parseValue(s string) (value, error) {
	switch {
	case s == "true":
		return true, nil
	case s == "false":
		return false, nil
	case strings.HasPrefix(s, `"`):
		str, rest, err := parseString(s)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(rest) != "" {
			return nil, fmt.Errorf("unexpected text after string")
		}
		return str, nil
	case strings.HasPrefix(s, "["):
		return parseArray(s)
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(s, "_", ""), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("unsupported value %q", s)
	}
	return n, nil
}

// parseString parses a basic "..." string at the start of s and returns the rest.
func parseString(s string) (string, string, error) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			return b.String(), s[i+1:], nil
		case '\\':
			if i+1 >= len(s) {
				return "", "", fmt.Errorf("unterminated string")
			}
			i++
			switch s[i] {
			case '"', '\\':
				b.WriteByte(s[i])
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				return "", "", fmt.Errorf("unsupported escape \\%c", s[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", "", fmt.Errorf("unterminated string")
}

func parseArray(s string) ([]string, error) {
	out := []string{}
	rest := strings.TrimSpace(s[1:])
	for {
		if strings.HasPrefix(rest, "]") {
			if strings.TrimSpace(rest[1:]) != "" {
				return nil, fmt.Errorf("unexpected text after array")
			}
			return out, nil
		}
		if !strings.HasPrefix(rest, `"`) {
			return nil, fmt.Errorf("arrays may only contain strings on one line")
		}
		str, r, err := parseString(rest)
		if err != nil {
			return nil, err
		}
		out = append(out, str)
		rest = strings.TrimSpace(r)
		if strings.HasPrefix(rest, ",") {
			rest = strings.TrimSpace(rest[1:])
		} else if !strings.HasPrefix(rest, "]") {
			return nil, fmt.Errorf("expected , or ] in array")
		}
	}
}
