package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
)

func runImport(dbOpts db.Options, edfPath string) error {
	log := logging.L("main")
	log.Info("importing EDF", "file_path", edfPath)

	d, err := db.Open(dbOpts)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer d.Close()

	study, err := d.ImportEDF(context.Background(), edfPath, domain.StudyAttrs{
		Lab:        "default",
		DeviceType: "EDF",
	})
	if err != nil {
		log.Error("import EDF failed", "file_path", edfPath, "err", err)
		return fmt.Errorf("import failed: %w", err)
	}

	fmt.Printf("Import complete:\n")
	fmt.Printf("  Study ID: %s\n", study.StudyID)
	if len(study.SSTableFiles) > 0 {
		fmt.Printf("  SSTable: %s\n", study.SSTableFiles[0].FilePath)
	}
	fmt.Printf("  Channels: %d\n", len(study.Channels))
	fmt.Printf("  Samples: %d\n", study.NumSamples)
	fmt.Printf("  Index range: [%d, %d)\n", study.StartIndex, study.EndIndex)

	return nil
}
