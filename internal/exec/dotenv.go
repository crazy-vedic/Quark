package exec

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// variableNameRE is the shape of a variable name in a .env file. Shell
// variables with other names (Windows has some, such as "=C:") are left out.
var variableNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// parseDotenv reads NAME=value lines. The last of two lines for one name wins.
//
// Blank lines, lines that start with # and an "export " prefix are ignored. An
// unquoted value ends at " #". A value in single quotes is taken as written; in
// double quotes, \n, \r, \t, \", \\ and \$ are escapes. A quoted value can span
// lines. $NAME is not expanded, so a password with a $ in it stays intact.
//
// Errors name the line but never show its text, which can hold a secret.
func parseDotenv(text string) (map[string]string, error) {
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	vars := make(map[string]string)
	for line := 1; text != ""; {
		current, rest, _ := strings.Cut(text, "\n")
		trimmed := strings.TrimSpace(current)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			text = rest
			line++
			continue
		}
		name, value, ok := strings.Cut(current, "=")
		name = strings.TrimSpace(name)
		if after, found := strings.CutPrefix(
			name,
			"export",
		); found &&
			strings.TrimLeft(after, " \t") != after {
			name = strings.TrimSpace(after)
		}
		if !ok {
			return nil, fmt.Errorf("line %d: expected NAME=value", line)
		}
		if !variableNameRE.MatchString(name) {
			return nil, fmt.Errorf("line %d: invalid variable name", line)
		}
		value = strings.TrimLeft(value, " \t")
		if value == "" || (value[0] != '"' && value[0] != '\'') {
			vars[name] = unquotedValue(value)
			text = rest
			line++
			continue
		}
		// A quoted value can go on after this line, so read it from the text.
		quoted := text[len(current)-len(value):]
		parsed, size, err := quotedValue(quoted)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		line += strings.Count(quoted[:size], "\n")
		after, next, _ := strings.Cut(quoted[size:], "\n")
		if after = strings.TrimSpace(after); after != "" && !strings.HasPrefix(after, "#") {
			return nil, fmt.Errorf("line %d: unexpected text after the closing quote", line)
		}
		vars[name] = parsed
		text = next
		line++
	}
	return vars, nil
}

// unquotedValue drops a trailing comment and the spaces around the value.
func unquotedValue(s string) string {
	if strings.HasPrefix(s, "#") {
		return ""
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
			s = s[:i]
			break
		}
	}
	return strings.TrimSpace(s)
}

// quotedValue reads the quoted value s starts with. It returns the value and the
// number of bytes it takes, both quotes included.
func quotedValue(s string) (value string, size int, err error) {
	quote := s[0]
	var out strings.Builder
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == quote:
			return out.String(), i + 1, nil
		case s[i] == '\\' && quote == '"' && i+1 < len(s):
			i++
			switch s[i] {
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case '"', '\\', '$':
				out.WriteByte(s[i])
			default:
				out.WriteByte('\\')
				out.WriteByte(s[i])
			}
		default:
			out.WriteByte(s[i])
		}
	}
	return "", 0, errors.New("the quote is not closed")
}
