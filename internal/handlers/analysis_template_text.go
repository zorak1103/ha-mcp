package handlers

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The parts of a Jinja template that matter for its literal text: comments, tags that render
// a value, all other tags (group 1 is the keyword) and the whitespace control of a tag, which
// removes the whitespace next to it.
var (
	templateCommentPattern   = regexp.MustCompile(`(?s)\{#.*?#\}`)
	templateOutputPattern    = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	templateLiteralPattern   = regexp.MustCompile(`'[^']*'|"[^"]*"`)
	templateTagPattern       = regexp.MustCompile(`(?s)\{%[-+]?\s*(\w*).*?%\}`)
	templateTrimLeftPattern  = regexp.MustCompile(`\s+(\{[{%#]-)`)
	templateTrimRightPattern = regexp.MustCompile(`(-[}%#]\})\s+`)
)

// These match an output tag, its literals reduced by markLiteral, whose rendered text can start
// or end with a separator: the literal opens or closes the expression or a branch of its
// inline if, or is a result argument of iif.
var (
	templateLeadingSeparator = regexp.MustCompile(
		`(?:^\{\{[-\s(]*|\belse[\s(]+)",[,x]"\s*(?:[~+]|if\b|else\b|-?\}\})|` + templateIifArgument + `",[,x]"\s*[,)]`)
	templateTrailingSeparator = regexp.MustCompile(
		`(?:^\{\{[-\s(]*|\belse[\s(]+|[~+]\s*)"[,x],"\s*(?:if\b|else\b|-?\}\})|` + templateIifArgument + `"[,x],"\s*[,)]`)
)

// templateIifArgument matches iif up to one of its own arguments, past calls in earlier ones.
const templateIifArgument = `\biif\((?:(?:[^()]|\([^()]*\))*,)?\s*`

// renderedValue stands for a rendered value in template text. No entity ID can hold it, so a
// part glued to a value (light.{{ room }}) is not taken for an ID.
const renderedValue = "?"

// templateText is the literal text of a template, cut at its tags. prev and next hold, for
// each piece, the pieces that can come directly before and after it in a rendering.
type templateText struct {
	pieces     []string
	prev, next [][]int
}

// templateBlock is an open if or for block of a template.
type templateBlock struct {
	before  int   // the piece before the block
	ends    []int // the last piece of every finished branch
	hasElse bool
}

func parseTemplateText(s string) *templateText {
	s = templateTrimLeftPattern.ReplaceAllString(s, "$1")
	s = templateTrimRightPattern.ReplaceAllString(s, "$1")
	s = templateCommentPattern.ReplaceAllString(s, "")
	s = templateOutputPattern.ReplaceAllStringFunc(s, renderedText)

	pieces := templateTagPattern.Split(s, -1)
	t := &templateText{pieces: pieces, prev: make([][]int, len(pieces)), next: make([][]int, len(pieces))}
	var open []*templateBlock
	for i, tag := range templateTagPattern.FindAllStringSubmatch(s, -1) {
		open = t.linkTag(i, tag[1], open)
	}
	return t
}

// renderedText returns the stand-in for an output tag: renderedValue, with a comma on each side
// where the tag can render a separator from a string literal ({{ ',' if not loop.last }}), so
// that the ID next to it stays a whole one. Literals that are only arguments or operands
// (split(' '), x == ' ') do not count.
func renderedText(output string) string {
	marked := templateLiteralPattern.ReplaceAllStringFunc(output, markLiteral)
	text := renderedValue
	if templateLeadingSeparator.MatchString(marked) {
		text = "," + text
	}
	if templateTrailingSeparator.MatchString(marked) {
		text += ","
	}
	return text
}

// markLiteral reduces a quoted string to two characters in double quotes, which say whether it
// starts and ends with a list separator (",") or not ("x").
func markLiteral(quoted string) string {
	mark := func(r rune) string {
		if r == ',' || unicode.IsSpace(r) {
			return ","
		}
		return "x"
	}
	literal := quoted[1 : len(quoted)-1]
	return `"` + mark(firstRune(literal)) + mark(lastRune(literal)) + `"`
}

// linkTag links the pieces around the tag after piece i and returns the blocks open after
// it. Any other tag than those of if and for separates its pieces: what a set block or a macro
// holds is not rendered in place.
func (t *templateText) linkTag(i int, keyword string, open []*templateBlock) []*templateBlock {
	if keyword == "if" || keyword == "for" {
		t.link(i, i+1)
		return append(open, &templateBlock{before: i})
	}
	if len(open) == 0 {
		return open
	}
	block := open[len(open)-1]
	switch keyword {
	case "elif", "else":
		block.ends = append(block.ends, i)
		block.hasElse = block.hasElse || keyword == "else"
		t.link(block.before, i+1)
	case "endif", "endfor":
		for _, end := range append(block.ends, i) {
			t.link(end, i+1)
		}
		if !block.hasElse {
			t.link(block.before, i+1)
		}
		return open[:len(open)-1]
	}
	return open
}

func (t *templateText) link(from, to int) {
	t.next[from] = append(t.next[from], to)
	t.prev[to] = append(t.prev[to], from)
}

// entityIDs returns the entity IDs in the text that some rendering shows as a whole.
func (t *templateText) entityIDs() []string {
	var ids []string
	for i, piece := range t.pieces {
		if piece == "" {
			continue
		}
		if !separates(firstRune(piece)) && !separated(t.pieces, t.prev, i, lastRune, map[int]bool{}) {
			piece = renderedValue + piece
		}
		if !separates(lastRune(piece)) && !separated(t.pieces, t.next, i, firstRune, map[int]bool{}) {
			piece += renderedValue
		}
		for _, part := range splitEntityIDString(piece) {
			// No entity ID ends in an underscore: a value follows it.
			if entityIDPattern.MatchString(part) && !strings.HasSuffix(part, "_") {
				ids = append(ids, part)
			}
		}
	}
	return ids
}

// separated reports whether some rendering has a separator, or the end of the text, next to
// piece i in the direction of links; nearest returns the character of a piece that faces i.
// visited keeps the search linear in the number of pieces.
func separated(pieces []string, links [][]int, i int, nearest func(string) rune, visited map[int]bool) bool {
	if len(links[i]) == 0 {
		return true
	}
	for _, j := range links[i] {
		if visited[j] {
			continue
		}
		visited[j] = true
		if pieces[j] != "" {
			if separates(nearest(pieces[j])) {
				return true
			}
			continue
		}
		if separated(pieces, links, j, nearest, visited) {
			return true
		}
	}
	return false
}

// separates reports whether r next to an entity ID ends it: whitespace and the delimiters of a
// list or JSON text do. Other punctuation does not, since it joins the parts of a path or URL.
func separates(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(`,"'()[]{}`, r)
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}
