package main

import (
	"strings"
	"testing"

	"github.com/swayam5342/subleq/web"
)

// start loads an example into a game without opening a window.
func start(t *testing.T, file string) *game {
	t.Helper()
	src, format, err := load("../../examples/" + file)
	if err != nil {
		t.Fatal(err)
	}
	g, err := newGame(src, format, 200000, file)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// play runs frames with the given input held, failing unless each one ends on port -6.
func play(t *testing.T, g *game, frames int, ax, ay, fire int64) web.State {
	t.Helper()
	var st web.State
	for range frames {
		if st = g.frame(ax, ay, fire); st.Err != "" || st.Halted || !g.scr.frameDone {
			t.Fatalf("err=%v halted=%v frameDone=%v", st.Err, st.Halted, g.scr.frameDone)
		}
	}
	return st
}

// colour returns the palette index of a pixel.
func colour(g *game, x, y int) int {
	p := g.scr.pix[(y*W+x)*4:]
	for i, c := range palette {
		if [4]byte(p[:4]) == c {
			return i
		}
	}
	return -1
}

func TestPaddle(t *testing.T) {
	g := start(t, "paddle.sqa")
	const white, yellow = 15, 14

	play(t, g, 1, 0, 0, 0)
	if colour(g, 56, 120) != white || colour(g, 71, 121) != white || colour(g, 55, 120) != 0 || colour(g, 72, 120) != 0 {
		t.Fatal("paddle not drawn at x=56..71")
	}
	if colour(g, 65, 21) != yellow || colour(g, 67, 23) != yellow || colour(g, 64, 20) != 0 {
		t.Fatal("ball not drawn at (65,21) after one move")
	}

	play(t, g, 100, 1, 0, 0) // hold right: paddle must stop at x=112
	if colour(g, 127, 120) != white || colour(g, 112, 121) != white || colour(g, 111, 120) != 0 {
		t.Fatal("paddle not clamped to x=112..127")
	}

	// paused by the debugger: the window keeps drawing but the CPU must not move
	g.s.Paused = true
	before := g.frame(0, 0, 0).Steps
	if after := g.frame(0, 0, 0).Steps; after != before {
		t.Fatalf("paused CPU ran %d instructions", after-before)
	}
	g.s.Paused = false

	play(t, g, 3000, 0, 0, 0) // several bounces, misses and resets

	// autopilot: follow the ball; it must never get past the paddle
	find := func(c, y0 int) (int, int) {
		for y := y0; y < H; y++ {
			for x := range W {
				if colour(g, x, y) == c {
					return x, y
				}
			}
		}
		return -1, -1
	}
	for i := range 3000 {
		bx, by := find(yellow, 0)
		if i > 50 && by > 121 { // the first frames may still show a miss from the idle run above
			t.Fatalf("frame %d: ball got past the paddle at (%d,%d)", i, bx, by)
		}
		var ax int64
		if p, _ := find(white, 120); bx > p+6 {
			ax = 1
		} else if bx < p+6 {
			ax = -1
		}
		play(t, g, 1, ax, 0, 0)
	}
}

func TestPaint(t *testing.T) {
	g := start(t, "paint.sqa")
	play(t, g, 10, 1, 1, 0) // brush moves diagonally from (64,64) to (74,74)
	for _, xy := range [][2]int{{65, 65}, {70, 70}, {74, 74}, {75, 75}, {0, 0}} {
		if colour(g, xy[0], xy[1]) != 15 {
			t.Fatalf("(%d,%d) not white", xy[0], xy[1])
		}
	}
	if colour(g, 64, 64) != 0 || colour(g, 76, 76) != 0 {
		t.Fatal("brush drew outside its path")
	}

	play(t, g, 3, 0, 0, 1) // holding Space changes colour once
	if c := colour(g, 1, 1); c != 14 {
		t.Fatalf("swatch colour %d after one press, want 14", c)
	}
	play(t, g, 1, 0, 0, 0)
	play(t, g, 1, 0, 0, 1)
	if c := colour(g, 1, 1); c != 13 {
		t.Fatalf("swatch colour %d after two presses, want 13", c)
	}

	play(t, g, 200, -1, 0, 0) // clamped at the left edge, still painting
	if colour(g, 0, 74) != 13 || colour(g, 1, 75) != 13 {
		t.Fatal("brush not clamped at x=0")
	}
}

func TestRainbow(t *testing.T) {
	g := start(t, "rainbow.sqa")
	play(t, g, 1, 0, 0, 0)
	seen := map[int]bool{}
	for y := 1; y < H; y++ {
		for x := 0; x < W-1; x++ {
			if colour(g, x, y) != colour(g, x+1, y-1) {
				t.Fatalf("(%d,%d) and (%d,%d) differ: bands are not diagonal", x, y, x+1, y-1)
			}
			seen[colour(g, x, y)] = true
		}
	}
	if len(seen) != 16 {
		t.Fatalf("%d colours on screen, want 16", len(seen))
	}
	want := colour(g, 8, 0)
	play(t, g, 8, 0, 0, 0)
	if colour(g, 0, 0) != want {
		t.Fatal("bands did not move 8 pixels in 8 frames")
	}
}

func TestDodge(t *testing.T) {
	g := start(t, "dodge.sqa")
	const green, red = 10, 12

	play(t, g, 1, 0, 0, 0)
	if colour(g, 61, 120) != green || colour(g, 66, 123) != green || colour(g, 67, 120) != 0 {
		t.Fatal("player not drawn at x=61..66, y=120..123")
	}
	if colour(g, 20, 2) != red || colour(g, 25, 7) != red {
		t.Fatal("block not drawn at (20,2)")
	}

	// standing still, the first blocks miss, and a later one hits
	crashed := false
	var st web.State
	for range 1500 {
		st = play(t, g, 1, 0, 0, 0)
		crashed = crashed || colour(g, 0, 0) == red
	}
	if !strings.HasPrefix(st.Output, "1\n2\n3\n") || !crashed {
		t.Fatalf("crashed=%v output=%q", crashed, st.Output)
	}
}

func TestPlotClips(t *testing.T) {
	s := &screen{pix: make([]byte, W*H*4)}
	for _, xy := range [][2]int64{{-1, 0}, {W, 0}, {0, -1}, {0, H}} {
		s.x, s.y = xy[0], xy[1]
		s.plot(15)
	}
	for _, b := range s.pix {
		if b != 0 {
			t.Fatal("off-screen plot wrote a pixel")
		}
	}
}
