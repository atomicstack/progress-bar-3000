package format

import (
	"fmt"
	"strconv"
	"strings"
)

type Resolver interface {
	Resolve(name string, width, precision int) string
}

type segmentKind int

const (
	segmentLiteral segmentKind = iota
	segmentToken
)

type segment struct {
	kind      segmentKind
	lit       string
	name      string
	width     int
	precision int
	minWidth  int
}

type Template struct {
	segments []segment
}

// Lines splits a template at literal newlines, preserving token names, widths,
// precision, escaped percent signs, and empty lines. Newlines in resolved token
// values remain part of their containing line.
func (t Template) Lines() []Template {
	lines := []Template{{}}
	for _, seg := range t.segments {
		if seg.kind != segmentLiteral {
			last := &lines[len(lines)-1]
			last.segments = append(last.segments, seg)
			continue
		}
		for i, literal := range strings.Split(seg.lit, "\n") {
			if i > 0 {
				lines = append(lines, Template{})
			}
			if literal != "" {
				last := &lines[len(lines)-1]
				last.segments = append(last.segments, segment{kind: segmentLiteral, lit: literal})
			}
		}
	}
	return lines
}

func Parse(in string) (Template, error) {
	var segments []segment
	var literal strings.Builder

	flushLiteral := func() {
		if literal.Len() == 0 {
			return
		}
		segments = append(segments, segment{kind: segmentLiteral, lit: literal.String()})
		literal.Reset()
	}

	for i := 0; i < len(in); i++ {
		ch := in[i]
		if ch != '%' {
			literal.WriteByte(ch)
			continue
		}

		if i+1 >= len(in) {
			return Template{}, fmt.Errorf("template: unterminated token at position %d", i)
		}

		next := in[i+1]
		if next == '%' {
			literal.WriteByte('%')
			i++
			continue
		}

		flushLiteral()

		if next == '{' || (next >= '0' && next <= '9') {
			token, nextIndex, err := parseBracedToken(in, i+1)
			if err != nil {
				return Template{}, err
			}
			segments = append(segments, token)
			i = nextIndex - 1
			continue
		}

		name, ok := aliasForRune(next)
		if !ok {
			return Template{}, fmt.Errorf("template: unknown token %q at position %d", string(next), i)
		}
		segments = append(segments, segment{kind: segmentToken, name: name})
		i++
	}

	flushLiteral()

	return Template{segments: segments}, nil
}

// TokenWidth reports the width prefix of the first occurrence of the named
// token (0 when it has none) and whether the token appears at all.
func (t Template) TokenWidth(name string) (int, bool) {
	for _, seg := range t.segments {
		if seg.kind == segmentToken && seg.name == name {
			return seg.width, true
		}
	}
	return 0, false
}

func (t Template) Render(r Resolver) string {
	var out strings.Builder
	for _, seg := range t.segments {
		switch seg.kind {
		case segmentLiteral:
			out.WriteString(seg.lit)
		case segmentToken:
			text := r.Resolve(seg.name, seg.width, seg.precision)
			// Only ASCII numeric fields have a minimum width, including any suffix.
			if padding := seg.minWidth - len(text); padding > 0 {
				out.WriteString(strings.Repeat(" ", padding))
			}
			out.WriteString(text)
		}
	}
	return out.String()
}

func parseWidth(in string, start int) (int, int, error) {
	end := start
	for end < len(in) && in[end] >= '0' && in[end] <= '9' {
		end++
	}
	width, err := strconv.Atoi(in[start:end])
	if err != nil {
		return 0, 0, fmt.Errorf("template: parse width at position %d: %w", start-1, err)
	}
	return width, end, nil
}

func parseBracedToken(in string, start int) (segment, int, error) {
	token := segment{kind: segmentToken}
	open := start
	if in[start] != '{' {
		var err error
		token.width, open, err = parseWidth(in, start)
		if err != nil {
			return segment{}, 0, err
		}
		if open >= len(in) || in[open] != '{' {
			return segment{}, 0, fmt.Errorf("template: expected '{' after width at position %d", start-1)
		}
	}

	close := strings.IndexByte(in[open+1:], '}')
	if close < 0 {
		return segment{}, 0, fmt.Errorf("template: unterminated token at position %d", open)
	}

	token.name = in[open+1 : open+1+close]
	if token.name == "" {
		return segment{}, 0, fmt.Errorf("template: empty token at position %d", open)
	}

	name, options, hasOptions := strings.Cut(token.name, ":")
	switch name {
	case "percent", "value", "rate":
		token.name = name
		if name == "rate" {
			token.precision = 2
		}
		if hasOptions {
			if err := token.parseNumericOptions(options); err != nil {
				return segment{}, 0, fmt.Errorf("template: %w at position %d", err, start-1)
			}
		}
	}

	return token, open + 1 + close + 1, nil
}

func (s *segment) parseNumericOptions(options string) error {
	const maxPrecision, maxWidth = 15, 1024
	digits, columns, hasWidth := strings.Cut(options, ":")
	precision, err := strconv.ParseUint(digits, 10, 8)
	if err != nil || precision > maxPrecision {
		return fmt.Errorf("%s precision must be an integer from 0 to %d", s.name, maxPrecision)
	}
	s.precision = int(precision)
	if hasWidth {
		width, err := strconv.ParseUint(columns, 10, 16)
		if err != nil || width > maxWidth {
			return fmt.Errorf("%s minimum width must be an integer from 0 to %d", s.name, maxWidth)
		}
		s.minWidth = int(width)
	}
	return nil
}

func aliasForRune(ch byte) (string, bool) {
	switch ch {
	case 'p':
		return "progress", true
	case 't':
		return "timer", true
	case 'e':
		return "eta", true
	default:
		return "", false
	}
}
