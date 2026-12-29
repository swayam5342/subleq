// Package web is a browser debugger for a SUBLEQ VM: load a program, step or
// run it, and watch the PC, the decoded instruction and its source line,
// memory and output.
//
// It either drives the machine itself (subleq gui), or, with Live set, watches
// one that something else runs (subleq-window): the page then polls, and its
// Run button pauses and resumes the machine instead of stepping it.
package web

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/swayam5342/subleq/asm"
	"github.com/swayam5342/subleq/core"
	"github.com/swayam5342/subleq/vm"
)

//go:embed index.html
var page []byte

const maxStepsPerRequest = 1_000_000 // keeps one request from hanging on an infinite loop

// Session is one machine plus its program. Handlers hold the lock; anything
// else that touches the VM or its devices must hold it too.
type Session struct {
	sync.Mutex

	Live   bool         // something else runs the machine; the page only watches and pauses it
	Paused bool         // a Live runner must not call Run while set
	OnLoad func(*vm.VM) // if set, called with each new VM, e.g. to attach devices
	Tee    io.Writer    // if set, console output is copied here too

	m    *vm.VM
	out  bytes.Buffer
	prog asm.Program
	src  source
	view int    // words of memory sent to the browser
	err  string // fault that stopped the machine
}

type source struct {
	Source, Format, Input string
}

// State is what the page shows.
type State struct {
	PC     core.Word            `json:"pc"`
	Steps  uint64               `json:"steps"`
	Halted bool                 `json:"halted"`
	Err    string               `json:"err,omitempty"`
	Ins    []core.Word          `json:"ins,omitempty"`
	Line   int                  `json:"line,omitempty"` // source line of the instruction at PC
	Output string               `json:"output"`
	Mem    []core.Word          `json:"mem"`
	Labels map[string]core.Word `json:"labels"`
	Live   bool                 `json:"live"`
	Paused bool                 `json:"paused"`
}

func (s *Session) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	mux.HandleFunc("GET /api/state", s.api(func(func(any) error) error { return nil }))
	mux.HandleFunc("GET /api/source", func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		defer s.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.src)
	})
	mux.HandleFunc("POST /api/load", s.api(func(decode func(any) error) error {
		var req source
		if err := decode(&req); err != nil {
			return err
		}
		return s.load(req)
	}))
	mux.HandleFunc("POST /api/step", s.api(func(decode func(any) error) error {
		var req struct{ N int }
		if err := decode(&req); err != nil {
			return err
		}
		s.Run(min(max(req.N, 1), maxStepsPerRequest), nil)
		return nil
	}))
	mux.HandleFunc("POST /api/pause", s.api(func(decode func(any) error) error {
		var req struct{ Paused bool }
		if err := decode(&req); err != nil {
			return err
		}
		s.Paused = req.Paused
		return nil
	}))
	return mux
}

// api runs fn under the lock and replies with the machine state.
func (s *Session) api(fn func(decode func(any) error) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		defer s.Unlock()
		if err := fn(json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.State())
	}
}

// Load assembles (format "asm") or parses (format "raw") a program and resets
// the machine onto it. input is what the program reads on port -1 (then EOF).
func (s *Session) Load(src, format, input string) error {
	s.Lock()
	defer s.Unlock()
	return s.load(source{src, format, input})
}

// bestEffort ignores write errors: a missing terminal (e.g. the window was
// double-clicked) must not fault the program, since the page still has the output.
type bestEffort struct{ w io.Writer }

func (b bestEffort) Write(p []byte) (int, error) {
	b.w.Write(p)
	return len(p), nil
}

func (s *Session) load(src source) error {
	var prog asm.Program
	if src.Format == "raw" {
		w, err := asm.ParseWords(strings.NewReader(src.Source))
		if err != nil {
			return err
		}
		prog.Words = w
	} else {
		p, err := asm.Assemble(src.Source)
		if err != nil {
			return err
		}
		prog = *p
	}
	var out io.Writer = &s.out
	if s.Tee != nil {
		out = io.MultiWriter(&s.out, bestEffort{s.Tee})
	}
	// Input is fixed text given up front, then EOF (-1). It cannot be typed while the program runs.
	m := vm.New(vm.Config{Stdin: strings.NewReader(src.Input), Stdout: out})
	if err := m.Load(prog.Words); err != nil {
		return err
	}
	if s.OnLoad != nil {
		s.OnLoad(m)
	}
	s.out.Reset()
	s.m, s.prog, s.src, s.err = m, prog, src, ""
	s.view = min(max(len(prog.Words)+32, 64), len(m.Memory()))
	return nil
}

// Run executes up to n instructions, stopping early on halt, fault, or when
// done (if non-nil) returns true. The caller must hold the lock.
func (s *Session) Run(n int, done func() bool) {
	if s.m == nil || s.err != "" {
		return
	}
	for i := 0; i < n && !s.m.CPU.Halted && (done == nil || !done()); i++ {
		if err := s.m.Step(); err != nil {
			s.err = err.Error()
			break
		}
	}
	s.m.Flush()
}

// State snapshots the machine. The caller must hold the lock, and must not
// keep Mem or Ins past releasing it (they share the VM's memory).
func (s *Session) State() State {
	// The whole output is sent on every poll, which gets slow if a program prints megabytes.
	st := State{Output: s.out.String(), Labels: s.prog.Labels, Err: s.err, Live: s.Live, Paused: s.Paused}
	if s.m == nil {
		return st
	}
	mem := s.m.Memory()
	pc := s.m.CPU.PC
	st.PC, st.Steps, st.Halted = pc, s.m.CPU.Steps, s.m.CPU.Halted
	if pc >= 0 && pc+3 <= core.Word(len(mem)) {
		st.Ins = mem[pc : pc+3]
		s.view = max(s.view, int(pc)+3) // keep a jump target visible
		if int(pc) < len(s.prog.Lines) {
			st.Line = s.prog.Lines[pc]
		}
	}
	st.Mem = mem[:s.view]
	return st
}
