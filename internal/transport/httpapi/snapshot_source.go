package httpapi

import (
	"context"
	storage "github.com/eegdb/eegdb-storage"
	"github.com/eegdb/eegdb/internal/application"
)

func (s *databaseScope) resolveWindowSource(ctx context.Context, snapshotID string) (application.StudyMetadataReader, application.MultiSignalQueryService, func(), error) {
	if snapshotID == "" {
		return s.services.StudyService, s.services.MultiSignalQueryService, func() {}, nil
	}
	return nil, nil, nil, storage.NotFound("snapshot", snapshotID)
}
