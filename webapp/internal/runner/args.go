package runner

import (
	"errors"
	"strings"
)

// SplitArgs splits a command-line string the way a simple shell would:
// whitespace separates fields, single/double quotes group text, and a
// backslash escapes the next character outside single quotes.
func SplitArgs(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	hasToken := false
	inSingle, inDouble := false, false
	escaped := false
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			hasToken = true
			continue
		}
		switch {
		case inSingle:
			if r == '\'' {
				inSingle = false
			} else {
				cur.WriteRune(r)
			}
		case inDouble:
			if r == '"' {
				inDouble = false
			} else if r == '\\' {
				escaped = true
			} else {
				cur.WriteRune(r)
			}
		case r == '\\':
			escaped = true
			hasToken = true
		case r == '\'':
			inSingle = true
			hasToken = true
		case r == '"':
			inDouble = true
			hasToken = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteRune(r)
			hasToken = true
		}
	}
	if inSingle || inDouble {
		return nil, errors.New("参数中的引号没有闭合")
	}
	if escaped {
		cur.WriteRune('\\')
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args, nil
}
