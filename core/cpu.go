// Package core implements the SUBLEQ instruction and nothing else.
//
// It has no memory, devices, loader or OS concepts. All state outside the
// program counter lives behind the Bus interface, which the host (see package
// vm) provides. This keeps the core small, deterministic and easy to test.
//
// Instruction semantics, for the three words a, b, c at PC:
//
//	a >= 0, b >= 0:  mem[b] = mem[b] - mem[a]; if mem[b] <= 0 { PC = c } else { PC += 3 }
//	a <  0, b >= 0:  mem[b] = In(a)            ; PC += 3   (input from port a)
//	a >= 0, b <  0:  Out(b, mem[a])            ; PC += 3   (output to port b)
//	a <  0, b <  0:  fault
//
// The machine halts when PC becomes negative (e.g. by branching to -1).
// The I/O convention matches Oleg Mazonka's classic sqrun: port -1 is the
// character console. What ports mean is entirely up to the host.
package core

import (
	"errors"
	"fmt"
)

// Word is the machine word. Arithmetic wraps on overflow (two's complement).
type Word = int64

// Bus is the CPU's view of memory.
type Bus interface {
	Load(addr Word) (Word, error)
	Store(addr Word, v Word) error
}

// IOBus is a Bus that also handles port I/O. If the bus given to Step does not
// implement it, any I/O instruction is a fault.
type IOBus interface {
	Bus
	In(port Word) (Word, error)
	Out(port Word, v Word) error
}

// Instr is one decoded instruction.
type Instr struct {
	A, B, C Word
}

func (i Instr) String() string { return fmt.Sprintf("%d %d %d", i.A, i.B, i.C) }

// ErrHalted is returned by Step when the CPU has already halted.
var ErrHalted = errors.New("cpu halted")

// Fault wraps an error that happened while executing the instruction at PC.
type Fault struct {
	PC  Word
	Ins Instr
	Err error
}

func (f *Fault) Error() string {
	return fmt.Sprintf("fault at pc=%d [%s]: %v", f.PC, f.Ins, f.Err)
}

func (f *Fault) Unwrap() error { return f.Err }

// CPU holds the only architectural state: the program counter.
type CPU struct {
	PC     Word
	Halted bool
	Steps  uint64 // instructions retired
}

// Reset puts the CPU back at address pc, running.
func (c *CPU) Reset(pc Word) {
	c.PC = pc
	c.Halted = pc < 0
	c.Steps = 0
}

// Decode reads the instruction at pc without executing it.
func Decode(bus Bus, pc Word) (Instr, error) {
	var ins Instr
	var err error
	if ins.A, err = bus.Load(pc); err != nil {
		return ins, err
	}
	if ins.B, err = bus.Load(pc + 1); err != nil {
		return ins, err
	}
	if ins.C, err = bus.Load(pc + 2); err != nil {
		return ins, err
	}
	return ins, nil
}

// Step executes exactly one instruction. On error the CPU state is unchanged
// (PC still points at the faulting instruction), so the host can inspect it.
func (c *CPU) Step(bus Bus) error {
	if c.Halted {
		return ErrHalted
	}
	if c.PC < 0 {
		c.Halted = true
		return nil
	}

	ins, err := Decode(bus, c.PC)
	if err != nil {
		return &Fault{PC: c.PC, Ins: ins, Err: err}
	}
	fault := func(err error) error { return &Fault{PC: c.PC, Ins: ins, Err: err} }

	next := c.PC + 3
	switch {
	case ins.A < 0 && ins.B < 0:
		return fault(errors.New("both operands are ports"))

	case ins.A < 0: // input
		io, ok := bus.(IOBus)
		if !ok {
			return fault(fmt.Errorf("input from port %d: bus has no I/O", ins.A))
		}
		v, err := io.In(ins.A)
		if err != nil {
			return fault(err)
		}
		if err := bus.Store(ins.B, v); err != nil {
			return fault(err)
		}

	case ins.B < 0: // output
		io, ok := bus.(IOBus)
		if !ok {
			return fault(fmt.Errorf("output to port %d: bus has no I/O", ins.B))
		}
		v, err := bus.Load(ins.A)
		if err != nil {
			return fault(err)
		}
		if err := io.Out(ins.B, v); err != nil {
			return fault(err)
		}

	default: // subtract and branch if <= 0
		va, err := bus.Load(ins.A)
		if err != nil {
			return fault(err)
		}
		vb, err := bus.Load(ins.B)
		if err != nil {
			return fault(err)
		}
		r := vb - va
		if err := bus.Store(ins.B, r); err != nil {
			return fault(err)
		}
		if r <= 0 {
			next = ins.C
		}
	}

	c.PC = next
	c.Steps++
	if c.PC < 0 {
		c.Halted = true
	}
	return nil
}
