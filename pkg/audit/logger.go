// Package audit keeps the EEGDB server audit vocabulary compatible with the
// shared JSONL audit implementation exposed by eegdb-storage.
package audit

import storage "github.com/EEG-DB/eegdb-storage"

type Action = storage.AuditAction
type Event = storage.AuditEvent
type Record = storage.AuditRecord
type Logger = storage.AuditLogger

const (
	ActionCreateStudy               = storage.AuditActionCreateStudy
	ActionUpdateStudy               = storage.AuditActionUpdateStudy
	ActionDeleteStudy               = storage.AuditActionDeleteStudy
	ActionListStudies               = storage.AuditActionListStudies
	ActionGetStudy                  = storage.AuditActionGetStudy
	ActionSearchStudies             = storage.AuditActionSearchStudies
	ActionQueryChannel              = storage.AuditActionQueryChannel
	ActionQueryChannels             = storage.AuditActionQueryChannels
	ActionQueryEvents               = storage.AuditActionQueryEvents
	ActionWriteEvents               = storage.AuditActionWriteEvents
	ActionReplaceEvents             = storage.AuditActionReplaceEvents
	ActionWriteSamples              = storage.AuditActionWriteSamples
	ActionFlushStudy                = storage.AuditActionFlushStudy
	ActionCompactStudy              = storage.AuditActionCompactStudy
	ActionQueryTrials               = storage.AuditActionQueryTrials
	ActionQueryEpochs               = storage.AuditActionQueryEpochs
	ActionQueryERP                  = storage.AuditActionQueryERP
	ActionQueryPSD                  = storage.AuditActionQueryPSD
	ActionQueryQuality              = storage.AuditActionQueryQuality
	ActionQueryQualityScore         = storage.AuditActionQueryQualityScore
	ActionQueryQualityScores        = storage.AuditActionQueryQualityScores
	ActionExportArrow               = storage.AuditActionExportArrow
	ActionExportEDF                 = storage.AuditActionExportEDF
	ActionImportEDF                 = storage.AuditActionImportEDF
	ActionAddQuality                = storage.AuditActionAddQuality
	ActionUpdateQuality             = storage.AuditActionUpdateQuality
	ActionDeleteQuality             = storage.AuditActionDeleteQuality
	ActionScanQuality               = storage.AuditActionScanQuality
	ActionRetentionDelete           = storage.AuditActionRetentionDelete
	ActionLoginSuccess       Action = "account_login_success"
	ActionLoginFailure       Action = "account_login_failure"
	ActionCreateUser         Action = "account_create"
	ActionDisableUser        Action = "account_disable"
	ActionEnableUser         Action = "account_enable"
	ActionResetPassword      Action = "account_password_reset"
	ActionGrantPermission    Action = "account_permission_grant"
	ActionRevokePermission   Action = "account_permission_revoke"
	ActionRotateSigningKey   Action = "account_signing_key_rotate"
	ActionChangeRole         Action = "account_role_change"
	ActionRevokeSession      Action = "account_session_revoke"
	ActionProcessAdminAccess Action = "process_admin_access"
)

var NewLogger = storage.NewAuditLogger
var NewLoggerWithLogID = storage.NewAuditLoggerWithLogID
