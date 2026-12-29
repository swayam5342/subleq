package main

import (
	"flag"
	"fmt"
	"net/http"

	"github.com/swayam5342/subleq/web"
)

func cmdGUI(args []string) error {
	fs := flag.NewFlagSet("gui", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	fs.Parse(args)
	fmt.Printf("subleq gui: open http://%s\n", *addr)
	return http.ListenAndServe(*addr, (&web.Session{}).Handler())
}
