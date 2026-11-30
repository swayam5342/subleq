// Command subleq assembles and runs SUBLEQ programs.
//
//	subleq run [flags] prog.sqa|prog.sq   run a program
//	subleq asm [-o out.sq] prog.sqa       assemble to plain words
//
// Files ending in .sq (or .txt) are treated as plain integer lists;
// anything else goes through the assembler. Override with -format.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/swayam5342/subleq/asm"
	"github.com/swayam5342/subleq/core"
	"github.com/swayam5342/subleq/vm"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(os.Args[2:])
	case "asm":
		err = cmdAsm(os.Args[2:])
	case "gui":
		err = cmdGUI(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		// allow "subleq prog.sqa" as shorthand for run
		err = cmdRun(os.Args[1:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "subleq:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  subleq run [-trace] [-steps N] [-mem N] [-dump A:B] [-stats] [-format auto|asm|raw] FILE
  subleq asm [-o OUT] [-labels] FILE
  subleq gui [-addr 127.0.0.1:8080]`)
	os.Exit(2)
}

func load(path, format string) ([]core.Word, map[string]core.Word, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	if format == "auto" {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".sq", ".txt":
			format = "raw"
		default:
			format = "asm"
		}
	}
	switch format {
	case "raw":
		w, err := asm.ParseWords(strings.NewReader(string(src)))
		return w, nil, err
	case "asm":
		p, err := asm.Assemble(string(src))
		if err != nil {
			return nil, nil, err
		}
		return p.Words, p.Labels, nil
	}
	return nil, nil, fmt.Errorf("unknown format %q", format)
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	trace := fs.Bool("trace", false, "log every instruction to stderr")
	steps := fs.Uint64("steps", 0, "max instructions (0 = unlimited)")
	mem := fs.Int("mem", 1<<16, "memory size in words")
	dump := fs.String("dump", "", "dump memory range A:B to stderr after run")
	stats := fs.Bool("stats", false, "print instruction count to stderr")
	format := fs.String("format", "auto", "input format: auto, asm, raw")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}

	prog, _, err := load(fs.Arg(0), *format)
	if err != nil {
		return err
	}

	cfg := vm.Config{MemSize: *mem, MaxSteps: *steps}
	if *trace {
		cfg.Trace = os.Stderr
	}
	m := vm.New(cfg)
	if err := m.Load(prog); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	runErr := m.Run(ctx)

	if *dump != "" {
		var a, b int64
		if _, err := fmt.Sscanf(*dump, "%d:%d", &a, &b); err != nil {
			return fmt.Errorf("bad -dump %q, want A:B", *dump)
		}
		m.Dump(os.Stderr, a, b)
	}
	if *stats {
		fmt.Fprintf(os.Stderr, "steps=%d pc=%d halted=%v\n", m.CPU.Steps, m.CPU.PC, m.CPU.Halted)
	}
	if errors.Is(runErr, vm.ErrStepLimit) {
		return fmt.Errorf("%w after %d steps (pc=%d)", runErr, m.CPU.Steps, m.CPU.PC)
	}
	return runErr
}

func cmdAsm(args []string) error {
	fs := flag.NewFlagSet("asm", flag.ExitOnError)
	out := fs.String("o", "", "output file (default stdout)")
	labels := fs.Bool("labels", false, "print the symbol table to stderr")
	fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}
	src, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	p, err := asm.Assemble(string(src))
	if err != nil {
		return err
	}
	if *labels {
		for name, addr := range p.Labels {
			fmt.Fprintf(os.Stderr, "%-12s %d\n", name, addr)
		}
	}
	w := os.Stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	return asm.Format(w, p.Words)
}
