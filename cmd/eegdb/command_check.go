package main

import (
	"context"
	"fmt"
	storageapi "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

type checkCommandService interface {
	Check(ctx context.Context) (*storageapi.IntegrityCheckResult, error)
}

func runCheck(ctx context.Context, service checkCommandService) (bool, error) {
	result, err := service.Check(ctx)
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
