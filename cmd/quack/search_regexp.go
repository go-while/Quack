package main

import (
	"bytes"
	"context"
	"errors"
	"regexp"
	resyntax "regexp/syntax"
	"strconv"
	"strings"
	"unicode/utf8"
)

// linePattern is a regular expression for project search. Like ripgrep, it
// matches within one line and never reports an empty match.
type linePattern struct {
	start *regexp.Regexp // from the start of a line
	after *regexp.Regexp // from later in a line, consuming one rune of context
	tree  *resyntax.Regexp
}

const regexpLine = rgLimit

func compilePattern(query string, o matchOptions) (*linePattern, error) {
	flags := resyntax.Perl
	if o.IgnoreCase {
		flags |= resyntax.FoldCase
	}
	tree, err := resyntax.Parse(query, flags)
	var start, after *regexp.Regexp
	if err == nil {
		// Have the expression itself end at a word edge, so that a|ab can
		// still match all of ab. matcher.next checks the edge on the left.
		body := "(" + tree.String() + ")"
		if o.WholeWord {
			body += `(?:$|[^_\pL\p{Nd}])`
		}
		if start, err = regexp.Compile(body); err == nil {
			after, err = regexp.Compile(`(?s:.)` + body)
		}
	}
	if err != nil {
		var bad *resyntax.Error
		if errors.As(err, &bad) {
			return nil, errors.New("Invalid regular expression: " + bad.Code.String())
		}
		return nil, err
	}
	return &linePattern{start, after, tree}, nil
}

// Find the first match at or after from in b, one line without its ending.
// Anchors and word boundaries still see the text before from.
func (p *linePattern) next(b []byte, from int) (int, int) {
	for from < len(b) {
		x, base := p.submatch(b, from)
		if x == nil {
			break
		}
		if x[2] < x[3] {
			return base + x[2], base + x[3]
		}
		_, n := utf8.DecodeRune(b[base+x[2]:])
		from = base + x[2] + max(1, n)
	}
	return -1, -1
}

// Groups are relative to base. The first is the whole expression.
func (p *linePattern) submatch(b []byte, from int) (x []int, base int) {
	re := p.start
	if from > 0 {
		_, n := utf8.DecodeLastRune(b[:from])
		re, base = p.after, from-n
	}
	return re.FindSubmatchIndex(b[base:]), base
}

// ripgrep only picks the files to scan. Without assertions the expression
// finds every file that Go would, even where their word rules differ.
func (p *linePattern) shortlist() string {
	var loosen func(*resyntax.Regexp) *resyntax.Regexp
	loosen = func(re *resyntax.Regexp) *resyntax.Regexp {
		copy := *re
		switch re.Op {
		case resyntax.OpBeginLine, resyntax.OpEndLine, resyntax.OpBeginText, resyntax.OpEndText, resyntax.OpWordBoundary, resyntax.OpNoWordBoundary:
			return &resyntax.Regexp{Op: resyntax.OpEmptyMatch}
		}
		copy.Sub = nil
		for _, sub := range re.Sub {
			copy.Sub = append(copy.Sub, loosen(sub))
		}
		return &copy
	}
	return loosen(p.tree).String()
}

var goEscape = regexp.MustCompile(`\\(?:x\{[0-9A-Fa-f]+\}|(?s:.))`)

// Python lacks two of the escapes in Go's normalized resyntax.
func (p *linePattern) python() string {
	return goEscape.ReplaceAllStringFunc(p.tree.String(), func(s string) string {
		if s == `\z` {
			return `\Z`
		}
		if code, ok := strings.CutPrefix(s, `\x{`); ok {
			n, _ := strconv.ParseUint(strings.TrimSuffix(code, "}"), 16, 32)
			hex := strconv.FormatUint(n, 16)
			return `\U` + strings.Repeat("0", 8-len(hex)) + hex
		}
		return s
	})
}

// Scan whole lines, counting them for the results. A line too long for
// ripgrep is searched in pieces.
func (m matcher) scanLines(ctx context.Context, t *tree, line *int, hit func(int, int) bool) error {
	size := 128 << 10
	buf := make([]byte, min(t.len(), size))
	for at := 0; at < t.len(); {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := buf[:min(len(buf), t.len()-at)]
		if err := readWindow(t, at, b); err != nil {
			return err
		}
		if at+len(b) < t.len() {
			if end := bytes.LastIndexByte(b, '\n'); end >= 0 {
				b = b[:end+1]
			} else if size < regexpLine {
				size *= 2
				buf = make([]byte, min(t.len()-at, size))
				continue
			}
		}
		for len(b) > 0 {
			row, rest, ended := bytes.Cut(b, []byte{'\n'})
			for from := 0; ; {
				lo, hi := m.next(row, from)
				if lo < 0 {
					break
				}
				if !hit(at+lo, at+hi) {
					return nil
				}
				from = hi
			}
			at += len(row)
			if ended {
				at++
				*line++
			}
			b = rest
		}
	}
	return nil
}

// Test a hit against its own line. Only the text just before it matters.
func (m matcher) matchesLine(t *tree, c cursor) bool {
	b, at := lineAround(t, c)
	i, j := m.next(b, at)
	return i == at && j == at+c.hi()-c.lo()
}

// The line of a hit, starting shortly before it, and where the hit starts.
func lineAround(t *tree, c cursor) ([]byte, int) {
	start := max(0, c.lo()-utf8.UTFMax)
	b := t.read(start, min(t.len(), c.hi()+64<<10))
	at := c.lo() - start
	if n := bytes.LastIndexByte(b[:at], '\n'); n >= 0 {
		b, at = b[n+1:], at-n-1
	}
	if n := bytes.IndexByte(b[at:], '\n'); n >= 0 {
		b = b[:at+n]
	}
	return b, at
}
