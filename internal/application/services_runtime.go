package application

import (
	"context"

	"github.com/eegdb/eegdb-storage/pkg/audit"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/maintenance"
)

// MaintenanceService provides administrative consistency and compaction tasks.
type MaintenanceService interface {
	CheckWithOptions(ctx context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error)
	CompactStudy(ctx context.Context, studyID string) error
}

// AccessTokenValidator validates a signed account access token.
type AccessTokenValidator interface {
	Enabled() bool
	ValidateAccessToken(ctx context.Context, token string) (auth.UserRecord, error)
}

// HTTPAuthService groups account login, management, and access-token validation.
type HTTPAuthService interface {
	AccessTokenValidator
	Login(ctx context.Context, username, password string) (string, auth.AccessClaims, error)
	CreateUser(ctx context.Context, username, password string, isAdmin bool) (auth.UserRecord, error)
	ListUsers(ctx context.Context) ([]auth.UserRecord, error)
	DisableUser(ctx context.Context, id int64) error
	EnableUser(ctx context.Context, id int64) error
	ResetPassword(ctx context.Context, id int64, password string) error
	ChangePassword(ctx context.Context, username, currentPassword, newPassword string) error
	SetAdmin(ctx context.Context, id int64, isAdmin bool) error
	RotateSessionSigningKey(ctx context.Context) error
	ListSessions(ctx context.Context, userID int64) ([]auth.SessionRecord, error)
	RevokeSession(ctx context.Context, sessionID string) error
	AuditSecurityEvent(ctx context.Context, action audit.Action, detail map[string]interface{})
	SetDatabasePermission(ctx context.Context, userID int64, databaseID string, permission auth.Role) error
	RevokeDatabasePermission(ctx context.Context, userID int64, databaseID string) error
}

// RuntimeService exposes protocol-independent operational data.
type RuntimeService interface {
	Audit(event audit.Event)
	Stats(ctx context.Context) (domain.RuntimeStats, error)
	StorageStats(ctx context.Context) (domain.StorageStats, error)
	MemTableStats() domain.MemTableStats
}

// TCPAuthService validates an access token during a TCP handshake.
type TCPAuthService interface {
	AccessTokenValidator
}
