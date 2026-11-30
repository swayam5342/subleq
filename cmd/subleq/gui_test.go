package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestGUI(t *testing.T) {
	srv := httptest.NewServer((&session{}).handler())
	defer srv.Close()

	post := func(path string, body any) (state, int) {
		b, _ := json.Marshal(body)
		resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var st state
		if resp.StatusCode == http.StatusOK {
			json.NewDecoder(resp.Body).Decode(&st)
		}
		return st, resp.StatusCode
	}
	run := func(file, input, want string) {
		src, err := os.ReadFile("../../examples/" + file)
		if err != nil {
			t.Fatal(err)
		}
		st, code := post("/api/load", map[string]string{"source": string(src), "input": input})
		if code != 200 || st.PC != 0 || st.Halted || len(st.Ins) != 3 {
			t.Fatalf("%s load: code=%d state=%+v", file, code, st)
		}
		st, _ = post("/api/step", map[string]int{"n": 1})
		if st.Steps != 1 {
			t.Fatalf("%s: steps=%d after one step", file, st.Steps)
		}
		st, _ = post("/api/step", map[string]int{"n": 100000})
		if !st.Halted || st.Err != "" || st.Output != want {
			t.Fatalf("%s: halted=%v err=%q output=%q", file, st.Halted, st.Err, st.Output)
		}
	}
	run("hello.sqa", "", "Hello, world!\n")
	run("echo.sqa", "hi there", "hi there")

	if _, code := post("/api/load", map[string]string{"source": "x y z"}); code != http.StatusBadRequest {
		t.Fatalf("bad source: code=%d, want 400", code)
	}
}
