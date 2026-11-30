package vm

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// Console is a byte-oriented terminal: In reads one byte (-1 on EOF),
// Out writes the low 8 bits of the value. Output is buffered and flushed
// on newline, before reading input, and when Run returns.
type Console struct {
	r *bufio.Reader
	w *bufio.Writer
}

func NewConsole(r io.Reader, w io.Writer) *Console {
	return &Console{r: bufio.NewReader(r), w: bufio.NewWriter(w)}
}

func (c *Console) In() (Word, error) {
	if err := c.w.Flush(); err != nil {
		return 0, err
	}
	b, err := c.r.ReadByte()
	if errors.Is(err, io.EOF) {
		return -1, nil
	}
	if err != nil {
		return 0, err
	}
	return Word(b), nil
}

func (c *Console) Out(v Word) error {
	b := byte(v)
	if err := c.w.WriteByte(b); err != nil {
		return err
	}
	if b == '\n' {
		return c.w.Flush()
	}
	return nil
}

func (c *Console) Flush() error { return c.w.Flush() }

// decimal prints numbers through the console. It is output-only.
type decimal struct{ con *Console }

func (d *decimal) In() (Word, error) { return 0, fmt.Errorf("decimal port is output-only") }

func (d *decimal) Out(v Word) error {
	_, err := d.con.w.WriteString(strconv.FormatInt(v, 10))
	return err
}
