// Package vm is a SUBLEQ virtual machine built around package core.
//
// The core only executes instructions. The VM supplies everything around it:
// bounded memory, port-mapped devices (console by default), program loading,
// step limits, cancellation, tracing and memory dumps.
package vm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/swayam5342/subleq/core"
)

type Word = core.Word

// Standard ports.
const (
	PortConsole Word = -1 // in: next byte from stdin (-1 on EOF); out: write byte
	PortDecimal Word = -2 // out: write value as a decimal integer
)

// ErrStepLimit is returned by Run when MaxSteps is reached.
var ErrStepLimit = errors.New("step limit reached")

// Device is a port-mapped device.
type Device interface {
	In() (Word, error)
	Out(v Word) error
}

// Config sets up a VM. Zero values give sensible defaults.
type Config struct {
	MemSize  int       // words of memory (default 1<<16)
	MaxSteps uint64    // 0 = unlimited
	Stdin    io.Reader // default os.Stdin
	Stdout   io.Writer // default os.Stdout
	Trace    io.Writer // if set, every instruction is logged here
}

// VM is a SUBLEQ machine: one core.CPU plus a bus with memory and devices.
type VM struct {
	CPU      core.CPU
	bus      *bus
	maxSteps uint64
	trace    io.Writer
	console  *Console
}

// New creates a VM with a console on port -1 and a decimal printer on port -2.
func New(cfg Config) *VM {
	if cfg.MemSize <= 0 {
		cfg.MemSize = 1 << 16
	}
	if cfg.Stdin == nil {
		cfg.Stdin = os.Stdin
	}
	if cfg.Stdout == nil {
		cfg.Stdout = os.Stdout
	}
	con := NewConsole(cfg.Stdin, cfg.Stdout)
	v := &VM{
		bus: &bus{
			mem:     make([]Word, cfg.MemSize),
			devices: map[Word]Device{},
		},
		maxSteps: cfg.MaxSteps,
		trace:    cfg.Trace,
		console:  con,
	}
	v.Attach(PortConsole, con)
	v.Attach(PortDecimal, &decimal{con: con})
	return v
}

// Attach maps a device to a (negative) port, replacing any existing one.
func (v *VM) Attach(port Word, d Device) {
	if port >= 0 {
		panic("vm: ports must be negative")
	}
	v.bus.devices[port] = d
}

// Load clears memory, copies the program to address 0 and resets the CPU.
func (v *VM) Load(program []Word) error {
	if len(program) > len(v.bus.mem) {
		return fmt.Errorf("program is %d words, memory is %d", len(program), len(v.bus.mem))
	}
	clear(v.bus.mem)
	copy(v.bus.mem, program)
	v.CPU.Reset(0)
	return nil
}

// Step runs one instruction.
func (v *VM) Step() error {
	if v.trace != nil && !v.CPU.Halted && v.CPU.PC >= 0 {
		v.traceInstr()
	}
	return v.CPU.Step(v.bus)
}

// Run executes until halt, fault, step limit or context cancellation.
// Console output is flushed before returning.
func (v *VM) Run(ctx context.Context) error {
	defer v.console.Flush()
	for !v.CPU.Halted {
		if v.maxSteps > 0 && v.CPU.Steps >= v.maxSteps {
			return ErrStepLimit
		}
		if v.CPU.Steps&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if err := v.Step(); err != nil {
			return err
		}
	}
	return nil
}

// Flush writes out any buffered console output (Run does this on return).
func (v *VM) Flush() error { return v.console.Flush() }

// Peek reads memory without going through the CPU.
func (v *VM) Peek(addr Word) (Word, error) { return v.bus.Load(addr) }

// Poke writes memory without going through the CPU.
func (v *VM) Poke(addr, val Word) error { return v.bus.Store(addr, val) }

// Memory returns the backing memory slice (shared, not copied).
func (v *VM) Memory() []Word { return v.bus.mem }

// Dump writes memory [from, to) in rows of 8 words.
func (v *VM) Dump(w io.Writer, from, to Word) {
	if from < 0 {
		from = 0
	}
	if to > Word(len(v.bus.mem)) {
		to = Word(len(v.bus.mem))
	}
	for a := from; a < to; a += 8 {
		fmt.Fprintf(w, "%06d:", a)
		for i := a; i < a+8 && i < to; i++ {
			fmt.Fprintf(w, " %6d", v.bus.mem[i])
		}
		fmt.Fprintln(w)
	}
}

func (v *VM) traceInstr() {
	pc := v.CPU.PC
	ins, err := core.Decode(v.bus, pc)
	if err != nil {
		fmt.Fprintf(v.trace, "%6d: <decode error: %v>\n", pc, err)
		return
	}
	show := func(addr Word) string {
		if addr < 0 {
			return fmt.Sprintf("port%d", addr)
		}
		val, err := v.bus.Load(addr)
		if err != nil {
			return "?"
		}
		return fmt.Sprint(val)
	}
	fmt.Fprintf(v.trace, "%6d: %6d %6d %6d   [a]=%s [b]=%s\n",
		pc, ins.A, ins.B, ins.C, show(ins.A), show(ins.B))
}

// bus implements core.IOBus over bounded memory and a port table.
type bus struct {
	mem     []Word
	devices map[Word]Device
}

func (b *bus) Load(a Word) (Word, error) {
	if a < 0 || a >= Word(len(b.mem)) {
		return 0, fmt.Errorf("load: address %d out of range [0,%d)", a, len(b.mem))
	}
	return b.mem[a], nil
}

func (b *bus) Store(a, val Word) error {
	if a < 0 || a >= Word(len(b.mem)) {
		return fmt.Errorf("store: address %d out of range [0,%d)", a, len(b.mem))
	}
	b.mem[a] = val
	return nil
}

func (b *bus) In(port Word) (Word, error) {
	d, ok := b.devices[port]
	if !ok {
		return 0, fmt.Errorf("no device on port %d", port)
	}
	return d.In()
}

func (b *bus) Out(port Word, val Word) error {
	d, ok := b.devices[port]
	if !ok {
		return fmt.Errorf("no device on port %d", port)
	}
	return d.Out(val)
}
