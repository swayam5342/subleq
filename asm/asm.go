// Package asm is a small two-pass assembler for SUBLEQ.
//
// Syntax (one statement per line, or several separated by ';'):
//
//	# comment                    everything after '#' is ignored
//	label:                       defines label = current address
//	a b c                        one instruction
//	a b                          c defaults to '?' (next instruction)
//	a                            same as "a a ?"  (clear a, fall through)
//	. 1 2 label "text\n" 'x'     raw data words; strings emit one word per byte
//
// Operands are expressions: numbers, labels, 'c' char literals and '?',
// joined with + and -. In an instruction '?' is the address of the next
// instruction; in a data statement it is the address of the next word.
// Example: "Z Z ?+3" skips the following instruction.
package asm

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/swayam5342/subleq/core"
)

type Word = core.Word

// Error reports a problem at a source line.
type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

type cell struct {
	expr string // unresolved operand, or "" if val is final
	val  Word
	next Word // value of '?' for this cell
	line int
}

// Program is the result of assembling: the words plus the symbol table.
type Program struct {
	Words  []Word
	Labels map[string]Word
	Lines  []int // 1-based source line of each word
}

// Assemble assembles source text.
func Assemble(src string) (*Program, error) {
	labels := map[string]Word{}
	var cells []cell

	for lineNo, line := range strings.Split(src, "\n") {
		lineNo++
		stmts, err := splitStatements(line)
		if err != nil {
			return nil, &Error{lineNo, err.Error()}
		}
		for _, toks := range stmts {
			// leading labels
			for len(toks) > 0 {
				t := toks[0]
				i := strings.IndexByte(t, ':')
				if i < 0 || t[0] == '"' || t[0] == '\'' {
					break
				}
				name := t[:i]
				if !isIdent(name) {
					return nil, &Error{lineNo, fmt.Sprintf("bad label %q", name)}
				}
				if _, dup := labels[name]; dup {
					return nil, &Error{lineNo, fmt.Sprintf("label %q redefined", name)}
				}
				labels[name] = Word(len(cells))
				if rest := t[i+1:]; rest != "" {
					toks[0] = rest
				} else {
					toks = toks[1:]
				}
			}
			if len(toks) == 0 {
				continue
			}

			if toks[0] == "." { // data
				for _, t := range toks[1:] {
					if t[0] == '"' {
						s, err := strconv.Unquote(t)
						if err != nil {
							return nil, &Error{lineNo, fmt.Sprintf("bad string %s", t)}
						}
						for i := 0; i < len(s); i++ {
							cells = append(cells, cell{val: Word(s[i]), line: lineNo})
						}
						continue
					}
					at := Word(len(cells))
					cells = append(cells, cell{expr: t, next: at + 1, line: lineNo})
				}
				continue
			}

			ops := toks
			switch len(ops) {
			case 1:
				ops = []string{ops[0], ops[0], "?"}
			case 2:
				ops = append(ops, "?")
			case 3:
			default:
				return nil, &Error{lineNo, fmt.Sprintf("instruction takes 1-3 operands, got %d", len(ops))}
			}
			next := Word(len(cells)) + 3
			for _, op := range ops {
				cells = append(cells, cell{expr: op, next: next, line: lineNo})
			}
		}
	}

	words := make([]Word, len(cells))
	lines := make([]int, len(cells))
	for i, c := range cells {
		lines[i] = c.line
		if c.expr == "" {
			words[i] = c.val
			continue
		}
		v, err := eval(c.expr, c.next, labels)
		if err != nil {
			return nil, &Error{c.line, err.Error()}
		}
		words[i] = v
	}
	return &Program{Words: words, Labels: labels, Lines: lines}, nil
}

// ParseWords reads a plain list of integers (whitespace or comma separated,
// '#' comments allowed). This is the format most SUBLEQ programs ship in.
func ParseWords(r io.Reader) ([]Word, error) {
	var out []Word
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 1<<26)
	line := 0
	for sc.Scan() {
		line++
		text := sc.Text()
		if i := strings.IndexByte(text, '#'); i >= 0 {
			text = text[:i]
		}
		for _, f := range strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r == ',' }) {
			v, err := strconv.ParseInt(f, 10, 64)
			if err != nil {
				return nil, &Error{line, fmt.Sprintf("bad number %q", f)}
			}
			out = append(out, v)
		}
	}
	return out, sc.Err()
}

// Format renders words as text, 3 per line, so it can be fed back to ParseWords.
func Format(w io.Writer, words []Word) error {
	bw := bufio.NewWriter(w)
	for i, v := range words {
		sep := " "
		if i%3 == 2 || i == len(words)-1 {
			sep = "\n"
		}
		fmt.Fprintf(bw, "%d%s", v, sep)
	}
	return bw.Flush()
}

// splitStatements tokenizes one line into statements (split on ';'),
// keeping quoted strings and char literals intact and dropping comments.
func splitStatements(line string) ([][]string, error) {
	var stmts [][]string
	var cur []string
	var tok strings.Builder
	flushTok := func() {
		if tok.Len() > 0 {
			cur = append(cur, tok.String())
			tok.Reset()
		}
	}
	flushStmt := func() {
		flushTok()
		if len(cur) > 0 {
			stmts = append(stmts, cur)
		}
		cur = nil
	}

	for i := 0; i < len(line); i++ {
		ch := line[i]
		switch {
		case ch == '#':
			flushStmt()
			return stmts, nil
		case ch == ';':
			flushStmt()
		case ch == ' ' || ch == '\t' || ch == '\r' || ch == ',':
			flushTok()
		case ch == '"' || ch == '\'':
			j := i + 1
			for ; j < len(line); j++ {
				if line[j] == '\\' {
					j++
					continue
				}
				if line[j] == ch {
					break
				}
			}
			if j >= len(line) {
				return nil, fmt.Errorf("unterminated %c", ch)
			}
			tok.WriteString(line[i : j+1])
			i = j
		default:
			tok.WriteByte(ch)
		}
	}
	flushStmt()
	return stmts, nil
}

// eval evaluates "term ((+|-) term)*".
func eval(expr string, next Word, labels map[string]Word) (Word, error) {
	var total Word
	sign := Word(1)
	i := 0
	expectTerm := true
	for i < len(expr) {
		ch := expr[i]
		if ch == '+' || ch == '-' {
			if ch == '-' {
				sign = -sign
			}
			i++
			expectTerm = true
			continue
		}
		if !expectTerm {
			return 0, fmt.Errorf("bad expression %q", expr)
		}
		j := i
		var v Word
		switch {
		case ch == '?':
			v, j = next, i+1
		case ch == '\'':
			end := i + 1
			for end < len(expr) && expr[end] != '\'' {
				if expr[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(expr) {
				return 0, fmt.Errorf("bad char literal in %q", expr)
			}
			lit := expr[i : end+1]
			r, err := strconv.Unquote(lit)
			if err != nil || len(r) == 0 {
				return 0, fmt.Errorf("bad char literal %s", lit)
			}
			v, j = Word([]rune(r)[0]), end+1
		case ch >= '0' && ch <= '9':
			for j < len(expr) && expr[j] >= '0' && expr[j] <= '9' {
				j++
			}
			n, err := strconv.ParseInt(expr[i:j], 10, 64)
			if err != nil {
				return 0, err
			}
			v = n
		case isIdentStart(rune(ch)):
			for j < len(expr) && isIdentChar(rune(expr[j])) {
				j++
			}
			name := expr[i:j]
			a, ok := labels[name]
			if !ok {
				return 0, fmt.Errorf("undefined label %q", name)
			}
			v = a
		default:
			return 0, fmt.Errorf("unexpected %q in %q", ch, expr)
		}
		total += sign * v
		sign = 1
		i = j
		expectTerm = false
	}
	if expectTerm {
		return 0, fmt.Errorf("incomplete expression %q", expr)
	}
	return total, nil
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdentChar(r rune) bool  { return isIdentStart(r) || unicode.IsDigit(r) }

func isIdent(s string) bool {
	if s == "" || !isIdentStart(rune(s[0])) {
		return false
	}
	for _, r := range s {
		if !isIdentChar(r) {
			return false
		}
	}
	return true
}
