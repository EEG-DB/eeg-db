package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/logging"
)

type queryCommandService interface {
	GetStudy(ctx context.Context, studyID string) (*domain.Study, error)
	QueryChannel(ctx context.Context, studyID string, channelID uint16) ([]int16, error)
}

func runQuery(ctx context.Context, service queryCommandService, studyID, channelName string) error {
	log := logging.L("main")
	log.Info("querying study", "study_id", studyID, "channel", channelName)

	study, err := service.GetStudy(ctx, studyID)
	if err != nil {
		log.Error("get study failed", "study_id", studyID, "err", err)
		return fmt.Errorf("get study: %w", err)
	}

	if len(study.SSTableFiles) == 0 {
		log.Error("no sstables for study", "study_id", studyID)
		return fmt.Errorf("no sstables for study %s", studyID)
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

	samples, err := service.QueryChannel(ctx, studyID, targetChID)
	if err != nil {
		log.Error("read channel failed", "channel_id", targetChID, "err", err)
		return fmt.Errorf("read channel: %w", err)
	}

	fmt.Printf("Study: %s\n", studyID)
	fmt.Printf("Channel: %s (ID: %d)\n", channelName, targetChID)
	fmt.Printf("Total samples: %d\n", len(samples))
	if len(samples) > 0 {
		fmt.Printf("First 10 samples: %v\n", samples[:min(10, len(samples))])
		fmt.Printf("Last 10 samples: %v\n", samples[max(0, len(samples)-10):])
	}

	return nil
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
