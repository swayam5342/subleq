package core

import (
	"errors"
	"testing"
)

// sliceBus is a minimal Bus for testing the core in isolation.
type sliceBus []Word

func (m sliceBus) Load(a Word) (Word, error) {
	if a < 0 || a >= Word(len(m)) {
		return 0, errors.New("out of range")
	}
	return m[a], nil
}

func (m sliceBus) Store(a, v Word) error {
	if a < 0 || a >= Word(len(m)) {
		return errors.New("out of range")
	}
	m[a] = v
	return nil
}

type ioBus struct {
	sliceBus
	in  []Word
	out []Word
}

func (b *ioBus) In(port Word) (Word, error) {
	if len(b.in) == 0 {
		return -1, nil
	}
	v := b.in[0]
	b.in = b.in[1:]
	return v, nil
}

func (b *ioBus) Out(port Word, v Word) error { b.out = append(b.out, v); return nil }

func TestSubtractNoBranch(t *testing.T) {
	// mem[4] = 10 - 3 = 7 > 0 -> fall through to pc 3
	m := sliceBus{3, 4, 99, 3, 10}
	var c CPU
	if err := c.Step(m); err != nil {
		t.Fatal(err)
	}
	if m[4] != 7 || c.PC != 3 {
		t.Fatalf("got mem[4]=%d pc=%d", m[4], c.PC)
	}
}

func TestSubtractBranch(t *testing.T) {
	// mem[3] = 3 - 3 = 0 <= 0 -> branch to 7
	m := sliceBus{3, 3, 7, 3}
	var c CPU
	if err := c.Step(m); err != nil {
		t.Fatal(err)
	}
	if m[3] != 0 || c.PC != 7 {
		t.Fatalf("got mem[3]=%d pc=%d", m[3], c.PC)
	}
}

func TestHalt(t *testing.T) {
	m := sliceBus{3, 3, -1, 0}
	var c CPU
	if err := c.Step(m); err != nil {
		t.Fatal(err)
	}
	if !c.Halted {
		t.Fatal("expected halt")
	}
	if err := c.Step(m); !errors.Is(err, ErrHalted) {
		t.Fatalf("expected ErrHalted, got %v", err)
	}
}

func TestIO(t *testing.T) {
	// read into mem[6], echo mem[6], halt
	b := &ioBus{sliceBus: sliceBus{-1, 6, 0, 6, -1, 0, 0}, in: []Word{'A'}}
	var c CPU
	for i := 0; i < 2; i++ {
		if err := c.Step(b); err != nil {
			t.Fatal(err)
		}
	}
	if len(b.out) != 1 || b.out[0] != 'A' {
		t.Fatalf("out = %v", b.out)
	}
}

func TestIOWithoutIOBusFaults(t *testing.T) {
	m := sliceBus{0, -1, 0}
	var c CPU
	var f *Fault
	if err := c.Step(m); !errors.As(err, &f) {
		t.Fatalf("expected Fault, got %v", err)
	}
	if c.PC != 0 {
		t.Fatal("PC must not move on fault")
	}
}
