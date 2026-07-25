package audit

import (
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
)

// Logger encodes audit records as JSONL to an injected output.
type Logger struct {
	output io.Writer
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
	return &Logger{output: output}
}

// Log appends one record.
func (l *Logger) Log(action, studyID string, detail map[string]interface{}) {
	if l == nil || l.output == nil {
		return
	}
	rec := Record{
		Time:   time.Now().UTC(),
		LogID:  common.ProcessLogID(),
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
