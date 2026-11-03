// Package audit keeps the EEGDB server audit vocabulary compatible with the
// shared JSONL audit implementation exposed by eegdb-storage.
package audit

import storageaudit "github.com/eegdb/eegdb-storage/pkg/audit"

type Action = storageaudit.Action
type Event = storageaudit.Event
type Record = storageaudit.Record
type Logger = storageaudit.Logger

const (
	ActionCreateStudy               = storageaudit.ActionCreateStudy
	ActionUpdateStudy               = storageaudit.ActionUpdateStudy
	ActionDeleteStudy               = storageaudit.ActionDeleteStudy
	ActionListStudies               = storageaudit.ActionListStudies
	ActionGetStudy                  = storageaudit.ActionGetStudy
	ActionSearchStudies             = storageaudit.ActionSearchStudies
	ActionQueryChannel              = storageaudit.ActionQueryChannel
	ActionQueryChannels             = storageaudit.ActionQueryChannels
	ActionQueryEvents               = storageaudit.ActionQueryEvents
	ActionWriteEvents               = storageaudit.ActionWriteEvents
	ActionReplaceEvents             = storageaudit.ActionReplaceEvents
	ActionWriteSamples              = storageaudit.ActionWriteSamples
	ActionFlushStudy                = storageaudit.ActionFlushStudy
	ActionCompactStudy              = storageaudit.ActionCompactStudy
	ActionQueryTrials               = storageaudit.ActionQueryTrials
	ActionQueryEpochs               = storageaudit.ActionQueryEpochs
	ActionQueryERP                  = storageaudit.ActionQueryERP
	ActionQueryPSD                  = storageaudit.ActionQueryPSD
	ActionQueryQuality              = storageaudit.ActionQueryQuality
	ActionQueryQualityScore         = storageaudit.ActionQueryQualityScore
	ActionQueryQualityScores        = storageaudit.ActionQueryQualityScores
	ActionExportArrow               = storageaudit.ActionExportArrow
	ActionExportEDF                 = storageaudit.ActionExportEDF
	ActionImportEDF                 = storageaudit.ActionImportEDF
	ActionAddQuality                = storageaudit.ActionAddQuality
	ActionUpdateQuality             = storageaudit.ActionUpdateQuality
	ActionDeleteQuality             = storageaudit.ActionDeleteQuality
	ActionScanQuality               = storageaudit.ActionScanQuality
	ActionRetentionDelete           = storageaudit.ActionRetentionDelete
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

var NewLogger = storageaudit.NewLogger
var NewLoggerWithLogID = storageaudit.NewLoggerWithLogID
