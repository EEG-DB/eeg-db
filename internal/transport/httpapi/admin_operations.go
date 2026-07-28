package httpapi

import (
	"context"

	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/maintenance"
	"github.com/eegdb/eegdb/pkg/quality"
	"github.com/eegdb/eegdb/pkg/server"
)

// databaseAdminOperations acquires a fresh runtime lease for each background
// job so the database cannot be deleted while asynchronous work is running.
type databaseAdminOperations struct {
	databaseServer *server.Server
	databaseID     string
}

func (o *databaseAdminOperations) CheckWithOptions(ctx context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error) {
	lease, err := o.databaseServer.AcquireDatabase(o.databaseID)
	if err != nil {
		return nil, err
	}
	defer lease.Release()
	return bootstrap.HTTPServices(lease.Database).CheckWithOptions(ctx, opts)
}

func (o *databaseAdminOperations) ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error) {
	lease, err := o.databaseServer.AcquireDatabase(o.databaseID)
	if err != nil {
		return domain.QualityScanReport{}, err
	}
	defer lease.Release()
	return bootstrap.HTTPServices(lease.Database).ScanQuality(ctx, studyID, opts)
}
