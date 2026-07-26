package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/db"
)

func runCheck(dbOpts db.Options) (bool, error) {
	d, err := db.Open(dbOpts)
	if err != nil {
		return false, fmt.Errorf("open database: %w", err)
	}
	defer d.Close()

	result, err := d.Check(context.Background())
	if err != nil {
		return false, err
	}

	fmt.Println("EEGDB integrity check")
	fmt.Printf("  OK: %v\n", result.OK)
	fmt.Printf("  Studies: %d\n", result.Studies)
	fmt.Printf("  Referenced SSTables: %d\n", result.ReferencedSSTables)
	fmt.Printf("  Checked SSTables: %d\n", result.CheckedSSTables)
	fmt.Printf("  Missing SSTables: %d\n", result.MissingSSTables)
	fmt.Printf("  Corrupt SSTables: %d\n", result.CorruptSSTables)
	fmt.Printf("  Remote-only SSTables: %d\n", result.RemoteOnlySSTables)
	fmt.Printf("  Orphan SSTables: %d\n", result.OrphanSSTables)
	if len(result.Issues) > 0 {
		fmt.Println("  Issues:")
		for _, issue := range result.Issues {
			if issue.StudyID != "" {
				fmt.Printf("    [%s] study=%s path=%s %s\n", issue.Severity, issue.StudyID, issue.FilePath, issue.Message)
			} else {
				fmt.Printf("    [%s] path=%s %s\n", issue.Severity, issue.FilePath, issue.Message)
			}
		}
	}
	return result.OK, nil
}
