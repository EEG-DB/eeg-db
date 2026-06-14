package audit

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// Logger appends JSONL audit records to a file.
type Logger struct {
	path string
	mu   sync.Mutex
}

// Record is one audit log entry.
type Record struct {
	Time   time.Time              `json:"time"`
	Action string                 `json:"action"`
	Study  string                 `json:"study_id,omitempty"`
	Detail map[string]interface{} `json:"detail,omitempty"`
}

// NewLogger creates an audit logger at path (append-only).
func NewLogger(path string) *Logger {
	return &Logger{path: path}
}

// Log appends one record.
func (l *Logger) Log(action, studyID string, detail map[string]interface{}) {
	if l == nil || l.path == "" {
		return
	}
	rec := Record{
		Time:   time.Now().UTC(),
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
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(data, '\n'))
}
