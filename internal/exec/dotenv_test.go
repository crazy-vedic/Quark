package exec

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseDotenv(t *testing.T) {
	vars, err := parseDotenv("\ufeff# comment\r\n" +
		"PLAIN=value\r\n" +
		"\n" +
		"  export SPACED = with spaces  \n" +
		"EXPORTED_NAME=1\n" +
		"export=odd but legal\n" +
		"EMPTY=\n" +
		"COMMENT=value # note\n" +
		"ONLY_COMMENT= # note\n" +
		"HASH=a#b\n" +
		"URL=https://x.test/?a=b&c=d#top\n" +
		"DOLLAR=pa$$word$HOME\n" +
		`SINGLE='as $is \n "x" # y' # note` + "\n" +
		`DOUBLE="tab\there \"q\" \\ \$5 \d"` + "\n" +
		"KEY=\"-----BEGIN-----\nabc=\n# not a comment\n-----END-----\"\n" +
		"after.multi-line=yes\n" +
		"PLAIN=last wins")
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"PLAIN":            "last wins",
		"SPACED":           "with spaces",
		"EXPORTED_NAME":    "1",
		"export":           "odd but legal",
		"EMPTY":            "",
		"COMMENT":          "value",
		"ONLY_COMMENT":     "",
		"HASH":             "a#b",
		"URL":              "https://x.test/?a=b&c=d#top",
		"DOLLAR":           "pa$$word$HOME",
		"SINGLE":           `as $is \n "x" # y`,
		"DOUBLE":           "tab\there \"q\" \\ $5 \\d",
		"KEY":              "-----BEGIN-----\nabc=\n# not a comment\n-----END-----",
		"after.multi-line": "yes",
	}, vars)
}

// An error names the line and never shows what is on it.
func TestParseDotenv_Errors(t *testing.T) {
	for text, want := range map[string]string{
		"A=1\nhunter2":                 "line 2: expected NAME=value",
		"\n\nhunter2 x=1":              "line 3: invalid variable name",
		"1hunter2=x":                   "line 1: invalid variable name",
		"A=\"two\nlines\"\nB='hunter2": "line 3: the quote is not closed",
		"A=\"two\nlines\" hunter2":     "line 2: unexpected text after the closing quote",
	} {
		_, err := parseDotenv(text)
		require.EqualError(t, err, want, "%q", text)
	}
}
