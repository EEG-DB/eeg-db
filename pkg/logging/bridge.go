package logging

import (
	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

// The server retains its logging API while storage owns shared settings,
// timing, and metrics. Both layers therefore observe the same process state.
type LogConfig = storage.LogConfig
type LogSettings = storage.LogSettings
type FileWriter = storage.FileWriter

var (
	Init                 = storage.InitLogging
	NewLogger            = storage.NewLogger
	ProcessLogID         = storage.ProcessLogID
	NewTraceID           = storage.NewTraceID
	ParseLevel           = storage.ParseLogLevel
	LevelString          = storage.LogLevelString
	ParseLevelString     = storage.ParseLogLevelString
	L                    = storage.ComponentLogger
	DefaultLogSettings   = storage.DefaultLogSettings
	GetLogSettings       = storage.GetLogSettings
	ApplyLogSettings     = storage.ApplyLogSettings
	ApplyLogSettingsJSON = storage.ApplyLogSettingsJSON
	SetSlowThreshold     = storage.SetSlowThreshold
	SlowThreshold        = storage.SlowThreshold
	Level                = storage.CurrentLogLevel
	SetLevel             = storage.SetLogLevel
	DebugEnabled         = storage.DebugEnabled
	PerfEnabled          = storage.PerfEnabled
	PerfVerbose          = storage.PerfVerbose
	SetPerfEnabled       = storage.SetPerfEnabled
	SetPerfVerbose       = storage.SetPerfVerbose
	StartTimer           = storage.StartTimer
	Trace                = storage.Trace
	ObserveOperation     = storage.ObserveOperation
	OperationMetrics     = storage.OperationMetrics
)
