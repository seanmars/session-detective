// Reconciliation harness (task 11): ingest the real source data into a scratch store.
//
//	go run ./prototype/reconcile prototype/reconcile/store.db
//
// The store is then compared with ccusage, tokscale and jq by hand.
package main

import (
	"fmt"
	"os"
	"time"

	"session-detective/internal/ingest"
	"session-detective/internal/store"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: reconcile <store path>")
		os.Exit(2)
	}
	st, err := store.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	defer st.Close()
	roots, err := ingest.DefaultRoots()
	if err != nil {
		panic(err)
	}
	for run := 1; run <= 2; run++ {
		start := time.Now()
		sum, err := ingest.Run(st, roots)
		if err != nil {
			panic(err)
		}
		fmt.Printf("run %d: files read=%d requests added=%d skipped=%d errors=%d in %v\n",
			run, sum.FilesRead, sum.RequestsAdded, sum.Skipped, len(sum.Errors), time.Since(start).Round(time.Millisecond))
		for _, e := range sum.Errors {
			fmt.Println("  error:", e)
		}
	}
}
