package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"

	"graphpulse/src/report"
	"graphpulse/src/web"
)

func serve(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	cardPath := flags.String("card", "results/card.json", "card JSON path")
	addr := flags.String("addr", "127.0.0.1:8080", "listen address")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *cardPath == "" || *addr == "" {
		usage(stderr)
		return 2
	}
	data, err := os.ReadFile(*cardPath)
	if err != nil {
		fmt.Fprintf(stderr, "card: %v\n", err)
		return 2
	}
	var card report.Card
	if err := json.Unmarshal(data, &card); err != nil {
		fmt.Fprintf(stderr, "card: %v\n", err)
		return 2
	}
	html, err := web.Render(card)
	if err != nil {
		fmt.Fprintf(stderr, "render: %v\n", err)
		return 1
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(html)
	})
	fmt.Fprintf(stdout, "serving %s\n", *addr)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		fmt.Fprintf(stderr, "serve: %v\n", err)
		return 1
	}
	return 0
}
