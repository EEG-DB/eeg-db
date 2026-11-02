package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/internal/application"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
	"github.com/eegdb/eegdb-storage/pkg/query"
)

type queryCommandService interface {
	GetStudyMetadata(ctx context.Context, studyID string) (*domain.StudyMetadata, error)
	QuerySignal(ctx context.Context, request application.SignalQuery) (application.SignalQueryResult, error)
}

func runQuery(ctx context.Context, service queryCommandService, studyID, channelName string) error {
	log := logging.L("main")
	log.Info("querying study", "study_id", studyID, "channel", channelName)

	study, err := service.GetStudyMetadata(ctx, studyID)
	if err != nil {
		log.Error("get study failed", "study_id", studyID, "err", err)
		return fmt.Errorf("get study: %w", err)
	}

	var targetChID uint16 = 0xFFFF
	for _, ch := range study.Channels {
		if ch.Label == channelName {
			targetChID = ch.ChannelID
			break
		}
	}
	if targetChID == 0xFFFF {
		log.Error("channel not found", "channel", channelName, "study_id", studyID)
		return fmt.Errorf("channel %s not found", channelName)
	}

	result, err := service.QuerySignal(ctx, application.SignalQuery{StudyID: studyID, ChannelID: targetChID})
	if err != nil {
		log.Error("read channel failed", "channel_id", targetChID, "err", err)
		return fmt.Errorf("read channel: %w", err)
	}

	fmt.Printf("Study: %s\n", studyID)
	fmt.Printf("Channel: %s (ID: %d)\n", channelName, targetChID)
	fmt.Printf("Total samples: %d\n", result.SampleCount)
	if result.SampleCount > 0 {
		fmt.Printf("First 10 samples: %v\n", sampleWindow(result.Samples, 0, min(10, result.SampleCount)))
		fmt.Printf("Last 10 samples: %v\n", sampleWindow(result.Samples, max(0, result.SampleCount-10), result.SampleCount))
	}

	return nil
}

func sampleWindow(values query.SampleValues, start, end int) any {
	switch {
	case values.Int16 != nil:
		return values.Int16[start:end]
	case values.Int24 != nil:
		return values.Int24[start:end]
	case values.Float32 != nil:
		return values.Float32[start:end]
	case values.Float64 != nil:
		return values.Float64[start:end]
	case values.Int64 != nil:
		return values.Int64[start:end]
	default:
		return nil
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
