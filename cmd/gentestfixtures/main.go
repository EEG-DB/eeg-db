//go:build cgo

// gentestfixtures generates sample EDF/BDF files under testdata/ for manual import/export tests.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/eegdb/eegdb/pkg/ingest"
)

func main() {
	dir := "testdata"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir: %v\n", err)
		os.Exit(1)
	}

	edf, err := ingest.CreateSampleEDF(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sample.edf: %v\n", err)
		os.Exit(1)
	}
	bdf, err := ingest.CreateSampleBDF(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sample.bdf: %v\n", err)
		os.Exit(1)
	}
	mis, err := ingest.CreateMisnamedBDFAsEDF(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sample_misnamed.edf: %v\n", err)
		os.Exit(1)
	}

	abs, _ := filepath.Abs(dir)
	fmt.Println("Generated test files in:", abs)
	fmt.Println(" ", edf)
	fmt.Println(" ", bdf)
	fmt.Println(" ", mis)
}
