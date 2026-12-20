//go:build cgo

// gentestfixtures generates sample EDF/BDF files under tests/testdata/ for manual import/export tests.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	edffixture "github.com/EEG-DB/eeg-db/internal/testutil/edf"
)

func main() {
	dir := "tests/testdata"
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir: %v\n", err)
		os.Exit(1)
	}

	edf, err := edffixture.CreateSampleEDF(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sample.edf: %v\n", err)
		os.Exit(1)
	}
	bdf, err := edffixture.CreateSampleBDF(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "sample.bdf: %v\n", err)
		os.Exit(1)
	}
	mis, err := edffixture.CreateMisnamedBDFAsEDF(dir)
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
