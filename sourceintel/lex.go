package sourceintel

import "strings"

// commentTracker follows the lexical comment state of one source file across
// its physical lines.
//
// The extractors used to look at one line at a time and decide from its first
// characters whether the line was a comment. That misses the two shapes a
// wrapped file produces: a block comment whose opening and closing lines are
// far apart, so the code between them still reads as code, and a call that is
// spread over several lines, so nothing is read at all. Both are ordinary
// formatting, not an edge case, and both change the answer: a registration
// inside a comment becomes a phantom route, and a wrapped one disappears.
type commentTracker struct {
	lang     string
	inBlock  bool
	inRaw    bool   // a backtick string still open from the previous line
	inTriple string // python: the triple quote currently open, otherwise ""
}

// scan returns the code text of one line with its comments removed, and
// whether nothing but comment or documentation text was left.
//
// String literals are copied through untouched, so a "//" inside a URL and a
// "#" inside a Python format string stay where they are.
func (t *commentTracker) scan(line string) (string, bool) {
	var b strings.Builder
	b.Grow(len(line))
	i := 0
	for i < len(line) {
		if t.inBlock {
			j := strings.Index(line[i:], "*/")
			if j < 0 {
				i = len(line)
				break
			}
			i += j + 2
			t.inBlock = false
			continue
		}
		if t.inRaw {
			j := strings.IndexByte(line[i:], '`')
			if j < 0 {
				b.WriteString(line[i:])
				i = len(line)
				break
			}
			b.WriteString(line[i : i+j+1])
			i += j + 1
			t.inRaw = false
			continue
		}
		if t.inTriple != "" {
			j := strings.Index(line[i:], t.inTriple)
			if j < 0 {
				i = len(line)
				break
			}
			b.WriteString(line[i : i+j+len(t.inTriple)])
			i += j + len(t.inTriple)
			t.inTriple = ""
			continue
		}
		c := line[i]
		switch {
		case c == '/' && i+1 < len(line) && line[i+1] == '*':
			t.inBlock = true
			i += 2
		case c == '/' && i+1 < len(line) && line[i+1] == '/':
			i = len(line)
		case c == '#' && t.hashComment():
			i = len(line)
		case t.lang == "python" && (strings.HasPrefix(line[i:], `"""`) || strings.HasPrefix(line[i:], "'''")):
			t.inTriple = line[i : i+3]
			b.WriteString(t.inTriple)
			i += 3
		case c == '"' || c == '\'' || c == '`':
			var closed bool
			i, closed = copyStringLiteral(&b, line, i)
			// A backtick string in Go or the JS family can run over several
			// lines. Carrying that state keeps a "/*" inside template text
			// from opening a comment over the rest of the file.
			if c == '`' && !closed && t.backtickMultiline() {
				t.inRaw = true
			}
		default:
			b.WriteByte(c)
			i++
		}
	}
	out := b.String()
	return out, strings.TrimSpace(out) == ""
}

// hashComment reports whether '#' starts a comment in this language. PHP reads
// it as one; Go, Java and the JS family do not, where '#' is either absent or
// part of a private field name.
func (t *commentTracker) hashComment() bool {
	return t.lang == "python" || t.lang == "php"
}

// backtickMultiline reports whether a backtick string in this language may
// continue past the end of a line.
func (t *commentTracker) backtickMultiline() bool {
	switch t.lang {
	case "go", "javascript", "typescript":
		return true
	default:
		return false
	}
}

// copyStringLiteral copies the literal starting at start (which points at the
// opening quote) into b and returns the index just past its closing quote. An
// unterminated literal runs to the end of the line, which is the closest a
// line-at-a-time reader can get to the truth.
func copyStringLiteral(b *strings.Builder, line string, start int) (int, bool) {
	quote := line[start]
	b.WriteByte(quote)
	i := start + 1
	for i < len(line) {
		if line[i] == '\\' && i+1 < len(line) {
			b.WriteString(line[i : i+2])
			i += 2
			continue
		}
		if line[i] == quote {
			b.WriteByte(quote)
			return i + 1, true
		}
		b.WriteByte(line[i])
		i++
	}
	return i, false
}

// codeLines scans every physical line of a file once and returns the code text
// of each line alongside a flag for the lines that held nothing but a comment
// or documentation string. Reading the file in one pass is what makes a block
// comment that spans lines behave like the comment it is.
func codeLines(lang string, lines []string) (code []string, commentOnly []bool) {
	tr := &commentTracker{lang: lang}
	code = make([]string, len(lines))
	commentOnly = make([]bool, len(lines))
	for i, line := range lines {
		code[i], commentOnly[i] = tr.scan(line)
	}
	return code, commentOnly
}

// parenDeltaOutsideStrings counts the () and [] a line opens minus the ones it
// closes, ignoring anything inside a string literal. A positive result means
// the line ends inside a call's argument list, which is the only shape a
// wrapped registration takes. Braces are deliberately not counted: an inline
// handler body opens one on the same line as a call that is already complete.
func parenDeltaOutsideStrings(line string) int {
	delta := 0
	i := 0
	for i < len(line) {
		c := line[i]
		if c == '"' || c == '\'' || c == '`' {
			i = skipStringLiteral(line, i)
			continue
		}
		switch c {
		case '(', '[':
			delta++
		case ')', ']':
			delta--
		}
		i++
	}
	return delta
}

// bracketDeltaOutsideStrings counts the (), [] and {} a line opens minus the
// ones it closes, ignoring anything inside a string literal. A positive result
// means the line ends inside a call or a block.
func bracketDeltaOutsideStrings(line string) int {
	delta := 0
	i := 0
	for i < len(line) {
		c := line[i]
		if c == '"' || c == '\'' || c == '`' {
			i = skipStringLiteral(line, i)
			continue
		}
		switch c {
		case '(', '[', '{':
			delta++
		case ')', ']', '}':
			delta--
		}
		i++
	}
	return delta
}

// skipStringLiteral returns the index just past the closing quote of the
// literal starting at start, or the end of the line when it never closes.
func skipStringLiteral(line string, start int) int {
	quote := line[start]
	i := start + 1
	for i < len(line) {
		if line[i] == '\\' && i+1 < len(line) {
			i += 2
			continue
		}
		if line[i] == quote {
			return i + 1
		}
		i++
	}
	return i
}

// maxStatementLines bounds how far a single wrapped call may reach. A call
// that has not closed by then is left to the single-line match, which is what
// the reader did before: better to miss one registration than to swallow a
// whole file into one statement.
const maxStatementLines = 40

// joinStatement reads a call or decorator that is wrapped over several lines.
// It returns the joined code text and the index of the last line it consumed.
// A blank line or a comment line ends the statement, so a broken call cannot
// run on into the next function.
func joinStatement(code []string, commentOnly []bool, start int) (string, int) {
	var b strings.Builder
	depth := 0
	end := start
	for i := start; i < len(code) && i < start+maxStatementLines; i++ {
		if i > start && (commentOnly[i] || strings.TrimSpace(code[i]) == "") {
			break
		}
		piece := strings.TrimSpace(code[i])
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(piece)
		depth += parenDeltaOutsideStrings(piece)
		end = i
		if depth <= 0 {
			break
		}
	}
	return b.String(), end
}

// statementAt returns the text a registration should be read from: the line
// itself when it is complete, and the joined statement when the line ends
// inside an open bracket.
func statementAt(code []string, commentOnly []bool, i int) (string, int) {
	line := strings.TrimSpace(code[i])
	if parenDeltaOutsideStrings(line) <= 0 {
		return line, i
	}
	return joinStatement(code, commentOnly, i)
}
