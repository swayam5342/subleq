package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/swayam5342/subleq/asm"
	"github.com/swayam5342/subleq/core"
	"github.com/swayam5342/subleq/vm"
)

//go:embed gui.html
var guiHTML []byte

const maxStepsPerRequest = 1_000_000 // keeps one request from hanging on an infinite loop

// session is the single machine the GUI drives.
type session struct {
	mu     sync.Mutex
	m      *vm.VM
	out    bytes.Buffer
	labels map[string]core.Word
	view   int    // words of memory sent to the browser
	err    string // fault that stopped the machine
}

type state struct {
	PC     core.Word            `json:"pc"`
	Steps  uint64               `json:"steps"`
	Halted bool                 `json:"halted"`
	Err    string               `json:"err,omitempty"`
	Ins    []core.Word          `json:"ins,omitempty"`
	Output string               `json:"output"`
	Mem    []core.Word          `json:"mem"`
	Labels map[string]core.Word `json:"labels"`
}

func cmdGUI(args []string) error {
	fs := flag.NewFlagSet("gui", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	fs.Parse(args)
	fmt.Printf("subleq gui: open http://%s\n", *addr)
	return http.ListenAndServe(*addr, (&session{}).handler())
}

func (s *session) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(guiHTML)
	})
	mux.HandleFunc("POST /api/load", s.api(func(d *json.Decoder) error {
		var req struct{ Source, Format, Input string }
		if err := d.Decode(&req); err != nil {
			return err
		}
		return s.load(req.Source, req.Format, req.Input)
	}))
	mux.HandleFunc("POST /api/step", s.api(func(d *json.Decoder) error {
		var req struct{ N int }
		if err := d.Decode(&req); err != nil {
			return err
		}
		s.step(min(max(req.N, 1), maxStepsPerRequest))
		return nil
	}))
	return mux
}

// api runs fn under the session lock and replies with the machine state.
func (s *session) api(fn func(*json.Decoder) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := fn(json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.state())
	}
}

func (s *session) load(src, format, input string) error {
	var words []core.Word
	var labels map[string]core.Word
	if format == "raw" {
		w, err := asm.ParseWords(strings.NewReader(src))
		if err != nil {
			return err
		}
		words = w
	} else {
		p, err := asm.Assemble(src)
		if err != nil {
			return err
		}
		words, labels = p.Words, p.Labels
	}
	// shortcut: stdin is fixed text given up front (EOF = -1), not typed live; add a blocking input device if interactive programs are needed.
	m := vm.New(vm.Config{Stdin: strings.NewReader(input), Stdout: &s.out})
	if err := m.Load(words); err != nil {
		return err
	}
	s.out.Reset()
	s.m, s.labels, s.err = m, labels, ""
	s.view = min(max(len(words)+32, 64), len(m.Memory()))
	return nil
}

func (s *session) step(n int) {
	if s.m == nil || s.err != "" {
		return
	}
	for i := 0; i < n && !s.m.CPU.Halted; i++ {
		if err := s.m.Step(); err != nil {
			s.err = err.Error()
			break
		}
	}
	s.m.Flush()
}

func (s *session) state() state {
	st := state{Output: s.out.String(), Labels: s.labels, Err: s.err}
	if s.m == nil {
		return st
	}
	mem := s.m.Memory()
	pc := s.m.CPU.PC
	st.PC, st.Steps, st.Halted = pc, s.m.CPU.Steps, s.m.CPU.Halted
	if pc >= 0 && pc+3 <= core.Word(len(mem)) {
		st.Ins = mem[pc : pc+3]
		s.view = max(s.view, int(pc)+3) // keep a jump target visible
	}
	st.Mem = mem[:s.view]
	return st
}
