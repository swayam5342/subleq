package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func call(t *testing.T, url, path string, body any) (State, int) {
	t.Helper()
	var resp *http.Response
	var err error
	if body == nil {
		resp, err = http.Get(url + path)
	} else {
		b, _ := json.Marshal(body)
		resp, err = http.Post(url+path, "application/json", strings.NewReader(string(b)))
	}
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var st State
	if resp.StatusCode == http.StatusOK {
		json.NewDecoder(resp.Body).Decode(&st)
	}
	return st, resp.StatusCode
}

func TestStandalone(t *testing.T) {
	srv := httptest.NewServer((&Session{}).Handler())
	defer srv.Close()

	run := func(file, input, want string) {
		src, err := os.ReadFile("../examples/" + file)
		if err != nil {
			t.Fatal(err)
		}
		st, code := call(t, srv.URL, "/api/load", map[string]string{"source": string(src), "input": input})
		if code != 200 || st.PC != 0 || st.Halted || len(st.Ins) != 3 || st.Line == 0 {
			t.Fatalf("%s load: code=%d state=%+v", file, code, st)
		}
		st, _ = call(t, srv.URL, "/api/step", map[string]int{"n": 1})
		if st.Steps != 1 {
			t.Fatalf("%s: steps=%d after one step", file, st.Steps)
		}
		st, _ = call(t, srv.URL, "/api/step", map[string]int{"n": 100000})
		if !st.Halted || st.Err != "" || st.Output != want {
			t.Fatalf("%s: halted=%v err=%q output=%q", file, st.Halted, st.Err, st.Output)
		}
	}
	run("hello.sqa", "", "Hello, world!\n")
	run("echo.sqa", "hi there", "hi there")

	if _, code := call(t, srv.URL, "/api/load", map[string]string{"source": "x y z"}); code != http.StatusBadRequest {
		t.Fatalf("bad source: code=%d, want 400", code)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }

func TestLive(t *testing.T) {
	var tee strings.Builder
	s := &Session{Live: true, Tee: &tee}
	if err := s.Load("Z Z ?\nA -1\nZ Z -1\nZ: . 0\nA: . 'A'", "asm", ""); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	if st, _ := call(t, srv.URL, "/api/state", nil); !st.Live || st.Paused || st.Line != 1 {
		t.Fatalf("initial state %+v", st)
	}
	if st, _ := call(t, srv.URL, "/api/pause", map[string]bool{"paused": true}); !st.Paused {
		t.Fatal("pause not applied")
	}
	if st, _ := call(t, srv.URL, "/api/step", map[string]int{"n": 2}); st.Line != 3 || st.Output != "A" || tee.String() != "A" {
		t.Fatalf("after 2 steps: line=%d output=%q tee=%q", st.Line, st.Output, tee.String())
	}
	// a broken terminal must not fault the program
	s.Tee = brokenWriter{}
	s.Load("A -1\nZ Z -1\nZ: . 0\nA: . 'A'", "asm", "")
	if st, _ := call(t, srv.URL, "/api/step", map[string]int{"n": 10}); st.Err != "" || !st.Halted || st.Output != "A" {
		t.Fatalf("with broken tee: err=%q halted=%v output=%q", st.Err, st.Halted, st.Output)
	}

	var src source
	resp, _ := http.Get(srv.URL + "/api/source")
	json.NewDecoder(resp.Body).Decode(&src)
	resp.Body.Close()
	if !strings.HasPrefix(src.Source, "A -1") || src.Format != "asm" {
		t.Fatalf("source = %+v", src)
	}
}
