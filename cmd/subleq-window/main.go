// Command subleq-window runs a SUBLEQ program in a desktop window with a
// 128x128, 16-colour screen and a keyboard, so programs can be 2D games.
// A browser debugger attached to the same CPU shows what it is executing and
// can pause, single-step and reload it.
//
//	subleq-window [-scale N] [-speed N] [-http ADDR] prog.sqa|prog.sq
//
// Ports (on top of the console on -1 and decimal printer on -2):
//
//	-3 out  cursor x
//	-4 out  cursor y
//	-5 out  draw colour 0-15 at the cursor, then x++ (off-screen is ignored)
//	-6 out  clear the screen to a colour
//	-6 in   end of frame: show it and wait for the next one (60 per second)
//	-7 in   horizontal input: -1 left (←/A), +1 right (→/D), else 0
//	-8 in   vertical input:   -1 up (↑/W),   +1 down (↓/S), else 0
//	-9 in   1 while Space or Z is held, else 0
package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/hajimehoshi/ebiten/v2"

	"github.com/swayam5342/subleq/vm"
	"github.com/swayam5342/subleq/web"
)

const W, H = 128, 128

const (
	portX     vm.Word = -3
	portY     vm.Word = -4
	portPlot  vm.Word = -5
	portFrame vm.Word = -6
	portAxisX vm.Word = -7
	portAxisY vm.Word = -8
	portFire  vm.Word = -9
)

// The classic 16-colour CGA palette.
var palette = [16][4]byte{
	{0x00, 0x00, 0x00, 0xff}, {0x00, 0x00, 0xaa, 0xff}, {0x00, 0xaa, 0x00, 0xff}, {0x00, 0xaa, 0xaa, 0xff},
	{0xaa, 0x00, 0x00, 0xff}, {0xaa, 0x00, 0xaa, 0xff}, {0xaa, 0x55, 0x00, 0xff}, {0xaa, 0xaa, 0xaa, 0xff},
	{0x55, 0x55, 0x55, 0xff}, {0x55, 0x55, 0xff, 0xff}, {0x55, 0xff, 0x55, 0xff}, {0x55, 0xff, 0xff, 0xff},
	{0xff, 0x55, 0x55, 0xff}, {0xff, 0x55, 0xff, 0xff}, {0xff, 0xff, 0x55, 0xff}, {0xff, 0xff, 0xff, 0xff},
}

// screen is the framebuffer plus the input the program sees this frame.
type screen struct {
	pix          []byte // RGBA, W*H*4
	x, y         vm.Word
	ax, ay, fire vm.Word
	frameDone    bool
}

// port adapts a pair of funcs to vm.Device; a nil func means that direction is unsupported.
type port struct {
	in  func() (vm.Word, error)
	out func(vm.Word) error
}

func (p port) In() (vm.Word, error) {
	if p.in == nil {
		return 0, errors.New("port is output-only")
	}
	return p.in()
}

func (p port) Out(v vm.Word) error {
	if p.out == nil {
		return errors.New("port is input-only")
	}
	return p.out(v)
}

// attach blanks the screen and wires it to a freshly loaded VM.
func (s *screen) attach(m *vm.VM) {
	s.clear(0)
	s.x, s.y = 0, 0
	set := func(dst *vm.Word) func(vm.Word) error { return func(v vm.Word) error { *dst = v; return nil } }
	get := func(src *vm.Word) func() (vm.Word, error) { return func() (vm.Word, error) { return *src, nil } }
	m.Attach(portX, port{out: set(&s.x)})
	m.Attach(portY, port{out: set(&s.y)})
	m.Attach(portPlot, port{out: s.plot})
	m.Attach(portFrame, port{in: func() (vm.Word, error) { s.frameDone = true; return 0, nil }, out: s.clear})
	m.Attach(portAxisX, port{in: get(&s.ax)})
	m.Attach(portAxisY, port{in: get(&s.ay)})
	m.Attach(portFire, port{in: get(&s.fire)})
}

func (s *screen) plot(c vm.Word) error {
	if s.x >= 0 && s.x < W && s.y >= 0 && s.y < H {
		copy(s.pix[(s.y*W+s.x)*4:], palette[c&15][:])
	}
	s.x++
	return nil
}

func (s *screen) clear(c vm.Word) error {
	for i := 0; i < len(s.pix); i += 4 {
		copy(s.pix[i:], palette[c&15][:])
	}
	return nil
}

type game struct {
	s      *web.Session // owns the VM; the debugger page shares it
	scr    *screen
	img    *ebiten.Image
	budget int // max instructions per frame, for programs that never wait on port -6
	name   string
	shown  string // last window title set
}

func newGame(src, format string, budget int, name string) (*game, error) {
	g := &game{scr: &screen{pix: make([]byte, W*H*4)}, budget: budget, name: name}
	g.s = &web.Session{Live: true, Tee: os.Stdout, OnLoad: g.scr.attach}
	if err := g.s.Load(src, format, ""); err != nil {
		return nil, err
	}
	return g, nil
}

// frame runs the CPU, unless the debugger paused it, until it ends the frame,
// halts, faults or uses its budget.
func (g *game) frame(ax, ay, fire vm.Word) web.State {
	g.s.Lock()
	defer g.s.Unlock()
	g.scr.ax, g.scr.ay, g.scr.fire = ax, ay, fire
	if !g.s.Paused {
		g.scr.frameDone = false
		g.s.Run(g.budget, func() bool { return g.scr.frameDone })
	}
	return g.s.State()
}

func (g *game) Update() error {
	key := func(keys ...ebiten.Key) vm.Word {
		for _, k := range keys {
			if ebiten.IsKeyPressed(k) {
				return 1
			}
		}
		return 0
	}
	st := g.frame(
		key(ebiten.KeyArrowRight, ebiten.KeyD)-key(ebiten.KeyArrowLeft, ebiten.KeyA),
		key(ebiten.KeyArrowDown, ebiten.KeyS)-key(ebiten.KeyArrowUp, ebiten.KeyW),
		key(ebiten.KeySpace, ebiten.KeyZ))

	title := "SUBLEQ — " + g.name
	switch {
	case st.Err != "":
		title += " (fault)"
	case st.Halted:
		title += " (halted)"
	case st.Paused:
		title += " (paused)"
	}
	if title != g.shown {
		if st.Err != "" {
			fmt.Fprintln(os.Stderr, "subleq-window:", st.Err)
		}
		ebiten.SetWindowTitle(title)
		g.shown = title
	}
	return nil
}

func (g *game) Draw(dst *ebiten.Image) {
	g.s.Lock() // the debugger can step the CPU, and so draw, from another goroutine
	g.img.WritePixels(g.scr.pix)
	g.s.Unlock()
	dst.DrawImage(g.img, nil)
}

func (g *game) Layout(int, int) (int, int) { return W, H }

// load reads a program file and says whether it is assembly or raw words.
func load(path string) (src, format string, err error) {
	b, err := os.ReadFile(path)
	format = "asm"
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sq", ".txt":
		format = "raw"
	}
	return string(b), format, err
}

func main() {
	scale := flag.Int("scale", 5, "window pixels per screen pixel")
	speed := flag.Int("speed", 200000, "max instructions per frame")
	addr := flag.String("http", "127.0.0.1:8080", `debugger address ("" to turn it off)`)
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: subleq-window [-scale N] [-speed N] [-http ADDR] FILE")
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *scale, *speed, *addr); err != nil {
		fmt.Fprintln(os.Stderr, "subleq-window:", err)
		os.Exit(1)
	}
}

func run(path string, scale, speed int, addr string) error {
	src, format, err := load(path)
	if err != nil {
		return err
	}
	g, err := newGame(src, format, speed, filepath.Base(path))
	if err != nil {
		return err
	}
	if addr != "" {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return fmt.Errorf("debugger: %w (use -http to pick another address)", err)
		}
		fmt.Printf("debugger: http://%s\n", ln.Addr())
		go http.Serve(ln, g.s.Handler())
	}
	g.img = ebiten.NewImage(W, H)
	ebiten.SetWindowSize(W*scale, H*scale)
	return ebiten.RunGame(g)
}
