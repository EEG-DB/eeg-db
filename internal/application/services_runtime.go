package application

import (
	"context"

	"github.com/eegdb/eegdb/pkg/audit"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/maintenance"
)

// MaintenanceService provides administrative consistency and compaction tasks.
type MaintenanceService interface {
	CheckWithOptions(ctx context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error)
	CompactStudy(ctx context.Context, studyID string) error
}

// HTTPAuthService groups authentication and token administration for HTTP.
type HTTPAuthService interface {
	Enabled() bool
	IssueNonce() ([]byte, error)
	ValidateProof(ctx context.Context, name string, nonce, proof []byte) (auth.TokenRecord, error)
	CreateToken(ctx context.Context, name string, role auth.Role) (string, auth.TokenRecord, error)
	ListTokens(ctx context.Context) ([]auth.TokenRecord, error)
	RevokeByID(ctx context.Context, id int64) error
}

// RuntimeService exposes operational data used by HTTP endpoints.
type RuntimeService interface {
	Audit(event audit.Event)
	Stats(ctx context.Context) (domain.RuntimeStats, error)
	StorageStats(ctx context.Context) (domain.StorageStats, error)
	MemTableStats() domain.MemTableStats
}

// TCPAuthService is the proof-authentication capability used during a TCP handshake.
type TCPAuthService interface {
	Enabled() bool
	ValidateTCPProof(ctx context.Context, name string, nonce, proof []byte) (auth.TokenRecord, error)
}

// TCPRuntimeService is the operational subset used by TCP sessions.
type TCPRuntimeService interface {
	Audit(event audit.Event)
	Stats(ctx context.Context) (domain.RuntimeStats, error)
	StorageStats(ctx context.Context) (domain.StorageStats, error)
	MemTableStats() domain.MemTableStats
}
