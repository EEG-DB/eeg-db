package logging

import (
	corelogging "github.com/eegdb/eegdb-storage/pkg/logging"
)

// The server retains its logging API while storage owns shared settings,
// timing, and metrics. Both layers therefore observe the same process state.
type LogConfig = corelogging.LogConfig
type LogSettings = corelogging.LogSettings
type FileWriter = corelogging.FileWriter

var (
	Init                 = corelogging.Init
	NewLogger            = corelogging.NewLogger
	ProcessLogID         = corelogging.ProcessLogID
	NewTraceID           = corelogging.NewTraceID
	ParseLevel           = corelogging.ParseLevel
	LevelString          = corelogging.LevelString
	ParseLevelString     = corelogging.ParseLevelString
	L                    = corelogging.L
	DefaultLogSettings   = corelogging.DefaultLogSettings
	GetLogSettings       = corelogging.GetLogSettings
	ApplyLogSettings     = corelogging.ApplyLogSettings
	ApplyLogSettingsJSON = corelogging.ApplyLogSettingsJSON
	SetSlowThreshold     = corelogging.SetSlowThreshold
	SlowThreshold        = corelogging.SlowThreshold
	Level                = corelogging.Level
	SetLevel             = corelogging.SetLevel
	DebugEnabled         = corelogging.DebugEnabled
	PerfEnabled          = corelogging.PerfEnabled
	PerfVerbose          = corelogging.PerfVerbose
	SetPerfEnabled       = corelogging.SetPerfEnabled
	SetPerfVerbose       = corelogging.SetPerfVerbose
	StartTimer           = corelogging.StartTimer
	Trace                = corelogging.Trace
	ObserveOperation     = corelogging.ObserveOperation
	OperationMetrics     = corelogging.OperationMetrics
)
