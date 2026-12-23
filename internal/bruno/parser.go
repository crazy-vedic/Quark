package bruno

import (
	"fmt"
	"strings"
)

// The .bru grammar, from packages/bruno-lang/v2 in the Bruno repository:
//
//	name {            a block; it ends at the first line that starts with "}"
//	  key: value      dictionary blocks hold pairs; "~key" is switched off
//	  "a key": v      a key may be quoted, with \" for a quote
//	  key: '''        a value may span lines
//	    text
//	  '''
//	  tags: [         a value may be a list with one item per line
//	    smoke
//	  ]
//	  @name('arg')    annotations stand on their own line before a pair
//	}
//
// Text blocks (bodies, scripts, docs) hold raw text indented by two spaces.
// Environment files also have "vars:secret [a, b]", "extends" and "color".

// block is one top-level block of a .bru file.
type block struct {
	name  string
	text  string   // text blocks
	pairs []pair   // dictionary blocks
	items []string // bracketed lists and single-line values
}

type pair struct {
	key         string
	value       string
	list        []string
	disabled    bool
	annotations []string // names only
}

// textBlocks are the blocks whose content is not read as pairs. assert is a
// dictionary in Bruno, but only its presence matters here.
var textBlocks = map[string]bool{
	"body": true, "body:json": true, "body:text": true, "body:xml": true,
	"body:sparql": true, "body:graphql": true, "body:graphql:vars": true,
	"script:pre-request": true, "script:post-response": true,
	"tests": true, "docs": true, "example": true, "assert": true,
}

// dictBlocks are the dictionary blocks this package reads. Other blocks are
// kept as text, so that a feature this importer does not know is reported
// instead of failing the import.
var dictBlocks = map[string]bool{
	"meta": true, "settings": true, "http": true, "grpc": true, "ws": true,
	"get": true, "post": true, "put": true, "delete": true, "patch": true,
	"options": true, "head": true, "connect": true, "trace": true,
	"headers": true, "query": true, "params:query": true, "params:path": true,
	"vars:pre-request": true, "vars:post-response": true, "vars": true,
	"auth": true, "auth:basic": true, "auth:bearer": true, "auth:digest": true,
	"auth:apikey": true, "auth:oauth2": true,
	"body:form-urlencoded": true, "body:multipart-form": true, "body:file": true,
}

type parser struct {
	src string
	pos int
	env bool
}

// parseBru parses a request, folder.bru or collection.bru file.
func parseBru(data []byte) ([]block, error) { return parse(data, false) }

// parseEnv parses a file of the environments directory.
func parseEnv(data []byte) ([]block, error) { return parse(data, true) }

func parse(data []byte, env bool) ([]block, error) {
	src := strings.TrimPrefix(string(data), "\ufeff")
	p := &parser{src: strings.ReplaceAll(src, "\r\n", "\n"), env: env}
	var blocks []block
	for {
		p.skip(" \t\n\r")
		if p.pos >= len(p.src) {
			return blocks, nil
		}
		b, err := p.block()
		if err != nil {
			return nil, err
		}
		blocks = append(blocks, b)
	}
}

// errorf reports a problem at the current line. Messages never quote file
// content, which may hold secrets.
func (p *parser) errorf(message string) error {
	line := 1 + strings.Count(p.src[:p.pos], "\n")
	return fmt.Errorf("line %d: %s", line, message)
}

func (p *parser) rest() string { return p.src[p.pos:] }

func (p *parser) skip(chars string) {
	for p.pos < len(p.src) && strings.IndexByte(chars, p.src[p.pos]) >= 0 {
		p.pos++
	}
}

func (p *parser) take(prefix string) bool {
	if strings.HasPrefix(p.rest(), prefix) {
		p.pos += len(prefix)
		return true
	}
	return false
}

// until returns the text up to the first of chars, or the rest of the file.
func (p *parser) until(chars string) string {
	rest := p.rest()
	if i := strings.IndexAny(rest, chars); i >= 0 {
		rest = rest[:i]
	}
	p.pos += len(rest)
	return rest
}

func isBlockName(name string) bool {
	if name == "" || len(name) > 100 {
		return false
	}
	for _, r := range name {
		isWord := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !isWord && !strings.ContainsRune(":-_", r) {
			return false
		}
	}
	return true
}

func (p *parser) block() (block, error) {
	var b block
	if p.env && p.take("color:") {
		b.name, b.items = "color", []string{strings.TrimSpace(p.until("\n"))}
		return b, nil
	}
	if p.env && p.take("extends:") {
		b.name, b.items = "extends", []string{strings.TrimSpace(p.until("\n"))}
		return b, nil
	}
	b.name = p.until(" \t\r\n{[")
	if !isBlockName(b.name) {
		return b, p.errorf("expected a block such as \"headers {\"")
	}
	p.skip(" \t")
	if p.env && p.take("[") {
		items, err := p.array()
		b.items = items
		return b, err
	}
	if !p.take("{") {
		return b, p.errorf("expected \"{\" after a block name")
	}
	if textBlocks[b.name] || !dictBlocks[b.name] {
		text, err := p.text()
		b.text = text
		return b, err
	}
	pairs, err := p.pairs()
	b.pairs = pairs
	return b, err
}

// text reads a text block and removes its two-space indentation.
func (p *parser) text() (string, error) {
	end := strings.Index(p.rest(), "\n}")
	if end < 0 {
		return "", p.errorf("a block is not closed")
	}
	text := strings.TrimLeft(p.rest()[:end], "\n")
	p.pos += end + len("\n}")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimPrefix(line, "  ")
	}
	return strings.Join(lines, "\n"), nil
}

func (p *parser) pairs() ([]pair, error) {
	var pairs []pair
	for {
		p.skip(" \t")
		switch {
		case p.pos >= len(p.src):
			return nil, p.errorf("a block is not closed")
		case p.take("\n}"):
			return pairs, nil
		case p.take("\n"):
			continue
		}
		item, err := p.pair()
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, item)
	}
}

func (p *parser) pair() (pair, error) {
	var out pair
	for {
		p.skip(" \t")
		name, ok, err := p.annotation()
		if err != nil {
			return out, err
		}
		if !ok {
			break
		}
		out.annotations = append(out.annotations, name)
	}
	var err error
	if out.key, out.disabled, err = p.key(); err != nil {
		return out, err
	}
	p.skip(" \t")
	if !p.take(":") {
		return out, p.errorf("expected \"key: value\"")
	}
	p.skip(" \t")
	return out, p.value(&out)
}

// key reads a plain or quoted key. A "~" in front switches the pair off.
func (p *parser) key() (key string, disabled bool, err error) {
	disabled = p.take("~")
	if !p.take(`"`) {
		return p.until(" \t\n:"), disabled, nil
	}
	var b strings.Builder
	for p.pos < len(p.src) && p.src[p.pos] != '\n' {
		switch {
		case p.take(`\"`):
			b.WriteByte('"')
		case p.take(`"`):
			return b.String(), disabled, nil
		default:
			b.WriteByte(p.src[p.pos])
			p.pos++
		}
	}
	return "", false, p.errorf("a quoted key is not closed")
}

// annotation reads "@name", "@name('arg')" and similar when it stands alone
// on its line. Otherwise nothing is consumed: "@name: value" is a pair.
func (p *parser) annotation() (string, bool, error) {
	start := p.pos
	if !p.take("@") {
		return "", false, nil
	}
	name := p.until("() \t\n:")
	if p.take("(") && !p.annotationArg() {
		return "", false, p.errorf("an annotation is not closed")
	}
	p.skip(" \t")
	if name == "" || !p.take("\n") {
		p.pos = start
		return "", false, nil
	}
	return name, true, nil
}

// annotationArg reads the text after "(" up to and including ")".
func (p *parser) annotationArg() bool {
	switch {
	case p.take("'''"):
		i := strings.Index(p.rest(), "'''")
		if i < 0 {
			return false
		}
		p.pos += i + len("'''")
		return p.take(")")
	case p.take("'"):
		p.until("'")
		return p.take("')")
	case p.take(`"`):
		for p.pos < len(p.src) && p.src[p.pos] != '"' {
			if p.src[p.pos] == '\\' {
				p.pos++
			}
			p.pos = min(p.pos+1, len(p.src))
		}
		return p.take(`")`)
	default:
		p.until(")")
		return p.take(")")
	}
}

// value reads a list, a multi-line value or the rest of the line.
func (p *parser) value(out *pair) error {
	if strings.HasPrefix(p.rest(), "'''") && (!p.env || strings.HasPrefix(p.rest(), "'''\n")) {
		return p.multiline(out)
	}
	if !p.env {
		if list, ok := p.list(); ok {
			out.list = list
			return nil
		}
	}
	out.value = strings.TrimSpace(p.until("\n"))
	return nil
}

func (p *parser) multiline(out *pair) error {
	p.pos += len("'''")
	end := strings.Index(p.rest(), "'''")
	if p.env {
		end = envBlockEnd(p.rest())
	}
	if end < 0 {
		return p.errorf("a ''' value is not closed")
	}
	lines := strings.Split(p.rest()[:end], "\n")
	for i, line := range lines {
		lines[i] = trimIndent(line)
	}
	p.pos += end + len("'''")
	out.value = strings.TrimSpace(strings.Join(lines, "\n"))
	// Only "@contentType(...)" may follow on the same line.
	tail := strings.TrimSpace(p.until("\n"))
	if tail == "" {
		return nil
	}
	if !strings.HasPrefix(tail, contentTypeMark) || !strings.HasSuffix(tail, ")") {
		return p.errorf("unexpected text after a ''' value")
	}
	out.value += " " + tail
	return nil
}

// envBlockEnd finds a closing ”' that starts its line.
func envBlockEnd(s string) int {
	for offset := 0; ; {
		i := strings.IndexByte(s[offset:], '\n')
		if i < 0 {
			return -1
		}
		offset += i + 1
		for offset < len(s) && (s[offset] == ' ' || s[offset] == '\t') {
			offset++
		}
		if strings.HasPrefix(s[offset:], "'''") {
			return offset
		}
	}
}

// trimIndent removes the four spaces Bruno indents multi-line values with.
func trimIndent(line string) string {
	for range 4 {
		if line == "" || (line[0] != ' ' && line[0] != '\t') {
			break
		}
		line = line[1:]
	}
	return line
}

// list reads "[", one word per line, "]". Text that is not such a list is
// left for a plain value.
func (p *parser) list() ([]string, bool) {
	start := p.pos
	if strings.TrimSpace(p.until("\n")) != "[" {
		p.pos = start
		return nil, false
	}
	items := []string{}
	for p.take("\n") {
		word := strings.TrimSpace(p.until("\n"))
		switch {
		case word == "":
			continue
		case word == "]":
			return items, true
		case !isBlockName(word):
			p.pos = start
			return nil, false
		}
		items = append(items, word)
	}
	p.pos = start
	return nil, false
}

// array reads the rest of "[a, ~b]" in an environment file.
func (p *parser) array() ([]string, error) {
	var items []string
	for {
		p.skip(" \t\n,")
		if p.pos >= len(p.src) {
			return nil, p.errorf("a list is not closed")
		}
		if p.take("]") {
			return items, nil
		}
		if _, ok, err := p.annotation(); err != nil {
			return nil, err
		} else if ok {
			continue
		}
		var item string
		if p.take(`"`) {
			item = p.until("\"\n")
			if !p.take(`"`) {
				return nil, p.errorf("a quoted name is not closed")
			}
		} else {
			item = strings.TrimSpace(p.until("\n[],"))
		}
		if item == "" {
			return nil, p.errorf("unexpected character in a list")
		}
		items = append(items, item)
	}
}
