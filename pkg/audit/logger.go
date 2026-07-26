package audit

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"
)

// Logger encodes audit records as JSONL to an injected output.
type Logger struct {
	output io.Writer
	logID  string
	mu     sync.Mutex
}

// Record is one audit log entry.
type Record struct {
	Time   time.Time              `json:"time"`
	LogID  string                 `json:"log_id"`
	Action string                 `json:"action"`
	Study  string                 `json:"study_id,omitempty"`
	Detail map[string]interface{} `json:"detail,omitempty"`
}

// NewLogger creates an audit encoder writing to output.
func NewLogger(output io.Writer) *Logger {
	return NewLoggerWithLogID(output, newLogID())
}

// NewLoggerWithLogID creates an audit encoder correlated with a process log ID.
func NewLoggerWithLogID(output io.Writer, logID string) *Logger {
	return &Logger{output: output, logID: logID}
}

// Log appends one record.
func (l *Logger) Log(action, studyID string, detail map[string]interface{}) {
	if l == nil || l.output == nil {
		return
	}
	rec := Record{
		Time:   time.Now().UTC(),
		LogID:  l.logID,
		Action: action,
		Study:  studyID,
		Detail: detail,
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.output.Write(append(data, '\n'))
}

func newLogID() string {
	var data [8]byte
	if _, err := rand.Read(data[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(data[:])
}
