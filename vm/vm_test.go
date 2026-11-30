package vm_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/swayam5342/subleq/asm"
	"github.com/swayam5342/subleq/core"
	"github.com/swayam5342/subleq/vm"
)

func runFile(t *testing.T, path, stdin string) (string, *vm.VM) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, err := asm.Assemble(string(src))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	m := vm.New(vm.Config{Stdin: strings.NewReader(stdin), Stdout: &out, MaxSteps: 1_000_000})
	if err := m.Load(p.Words); err != nil {
		t.Fatal(err)
	}
	if err := m.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	return out.String(), m
}

func TestHello(t *testing.T) {
	out, m := runFile(t, "../examples/hello.sqa", "")
	if out != "Hello, world!\n" {
		t.Fatalf("got %q", out)
	}
	if !m.CPU.Halted {
		t.Fatal("not halted")
	}
}

func TestEcho(t *testing.T) {
	out, _ := runFile(t, "../examples/echo.sqa", "subleq rocks\n")
	if out != "subleq rocks\n" {
		t.Fatalf("got %q", out)
	}
}

func TestCountdown(t *testing.T) {
	out, _ := runFile(t, "../examples/countdown.sqa", "")
	want := "10\n9\n8\n7\n6\n5\n4\n3\n2\n1\nliftoff\n"
	if out != want {
		t.Fatalf("got %q", out)
	}
}

func TestStepLimit(t *testing.T) {
	// infinite loop: Z Z 0
	m := vm.New(vm.Config{MaxSteps: 100, Stdout: &bytes.Buffer{}})
	m.Load([]core.Word{3, 3, 0, 0})
	if err := m.Run(context.Background()); !errors.Is(err, vm.ErrStepLimit) {
		t.Fatalf("want ErrStepLimit, got %v", err)
	}
}

func TestOutOfRangeFaults(t *testing.T) {
	m := vm.New(vm.Config{MemSize: 8, Stdout: &bytes.Buffer{}})
	m.Load([]core.Word{100, 0, 0})
	var f *core.Fault
	if err := m.Run(context.Background()); !errors.As(err, &f) {
		t.Fatalf("want Fault, got %v", err)
	}
}

func TestCancel(t *testing.T) {
	m := vm.New(vm.Config{Stdout: &bytes.Buffer{}})
	m.Load([]core.Word{3, 3, 0, 0})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := m.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("want Canceled, got %v", err)
	}
}

// A custom device shows the VM is extensible without touching the core.
type counter struct{ n core.Word }

func (c *counter) In() (core.Word, error) { c.n++; return c.n, nil }
func (c *counter) Out(core.Word) error    { return nil }

func TestCustomDevice(t *testing.T) {
	m := vm.New(vm.Config{Stdout: &bytes.Buffer{}})
	m.Attach(-5, &counter{})
	// x = in(-5); x = in(-5); halt
	m.Load([]core.Word{-5, 9, 3, -5, 9, 6, 10, 10, -1, 0, 0})
	if err := m.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v, _ := m.Peek(9); v != 2 {
		t.Fatalf("x = %d", v)
	}
}
