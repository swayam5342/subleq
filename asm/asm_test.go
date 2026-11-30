package asm

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestAssembleForms(t *testing.T) {
	p, err := Assemble(`
start: Z          # Z Z ?
       a Z        # a Z ?
       Z Z -1
Z: . 0
a: . 'A' "hi" ?+1
`)
	if err != nil {
		t.Fatal(err)
	}
	want := []Word{9, 9, 3, 10, 9, 6, 9, 9, -1, 0, 'A', 'h', 'i', 15}
	if !reflect.DeepEqual(p.Words, want) {
		t.Fatalf("got  %v\nwant %v", p.Words, want)
	}
	if p.Labels["a"] != 10 {
		t.Fatalf("a = %d", p.Labels["a"])
	}
}

func TestSemicolonsAndExpr(t *testing.T) {
	p, err := Assemble("x: x x ?+3; . x+1-2")
	if err != nil {
		t.Fatal(err)
	}
	want := []Word{0, 0, 6, -1}
	if !reflect.DeepEqual(p.Words, want) {
		t.Fatalf("got %v", p.Words)
	}
}

func TestErrors(t *testing.T) {
	for _, src := range []string{
		"a b c d",
		"x x nope",
		"l: Z; l: Z",
		`. "open`,
		"x x 1+",
	} {
		if _, err := Assemble(src); err == nil {
			t.Errorf("expected error for %q", src)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	words := []Word{1, -2, 3, 4}
	var buf bytes.Buffer
	Format(&buf, words)
	got, err := ParseWords(strings.NewReader(buf.String()))
	if err != nil || !reflect.DeepEqual(got, words) {
		t.Fatalf("got %v, %v", got, err)
	}
}
