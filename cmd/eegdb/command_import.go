package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
)

type importCommandService interface {
	ImportEDF(
		ctx context.Context,
		source io.Reader,
		originalName string,
		attrs domain.StudyAttrs,
		metadata *domain.SourceFileMetadata,
	) (*domain.StudyMetadata, error)
}

func runImport(ctx context.Context, service importCommandService, edfPath string) (*domain.StudyMetadata, error) {
	log := logging.L("main")
	log.Info("importing EDF", "file_path", edfPath)

	file, err := os.Open(edfPath)
	if err != nil {
		return nil, fmt.Errorf("open import file: %w", err)
	}
	defer file.Close()

	study, err := service.ImportEDF(ctx, file, filepath.Base(edfPath), domain.StudyAttrs{
		Lab:        "default",
		DeviceType: "EDF",
	}, nil)
	if err != nil {
		log.Error("import EDF failed", "file_path", edfPath, "err", err)
		return nil, fmt.Errorf("import failed: %w", err)
	}

	fmt.Printf("Import complete:\n")
	fmt.Printf("  Study ID: %s\n", study.StudyID)
	fmt.Printf("  Channels: %d\n", len(study.Channels))
	fmt.Printf("  Samples: %d\n", study.NumSamples)
	fmt.Printf("  Index range: [%d, %d)\n", study.StartIndex, study.EndIndex)

	return study, nil
}
