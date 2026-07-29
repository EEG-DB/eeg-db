package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
)

type importCommandService interface {
	ImportEDF(ctx context.Context, filePath string, attrs domain.StudyAttrs) (*domain.Study, error)
}

func runImport(ctx context.Context, service importCommandService, edfPath string) (*domain.Study, error) {
	log := logging.L("main")
	log.Info("importing EDF", "file_path", edfPath)

	study, err := service.ImportEDF(ctx, edfPath, domain.StudyAttrs{
		Lab:        "default",
		DeviceType: "EDF",
	})
	if err != nil {
		log.Error("import EDF failed", "file_path", edfPath, "err", err)
		return nil, fmt.Errorf("import failed: %w", err)
	}

	fmt.Printf("Import complete:\n")
	fmt.Printf("  Study ID: %s\n", study.StudyID)
	if len(study.SSTableFiles) > 0 {
		fmt.Printf("  SSTable: %s\n", study.SSTableFiles[0].FilePath)
	}
	fmt.Printf("  Channels: %d\n", len(study.Channels))
	fmt.Printf("  Samples: %d\n", study.NumSamples)
	fmt.Printf("  Index range: [%d, %d)\n", study.StartIndex, study.EndIndex)

	return study, nil
}
