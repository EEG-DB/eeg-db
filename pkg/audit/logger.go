package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/eegdb/eegdb/pkg/common"
)

// Logger appends JSONL audit records to a file.
type Logger struct {
	path       string
	mu         sync.Mutex
	maxBytes   int64
	maxBackups int
}

// Record is one audit log entry.
type Record struct {
	Time   time.Time              `json:"time"`
	LogID  string                 `json:"log_id"`
	Action string                 `json:"action"`
	Study  string                 `json:"study_id,omitempty"`
	Detail map[string]interface{} `json:"detail,omitempty"`
}

// NewLogger creates an audit logger at path (append-only).
func NewLogger(path string) *Logger {
	return &Logger{path: path}
}

// NewRotatingLogger creates an audit logger with size-based backup rotation.
func NewRotatingLogger(path string, maxSizeMB int64, maxBackups int) *Logger {
	return &Logger{
		path:       path,
		maxBytes:   maxSizeMB * 1024 * 1024,
		maxBackups: maxBackups,
	}
}

// Log appends one record.
func (l *Logger) Log(action, studyID string, detail map[string]interface{}) {
	if l == nil || l.path == "" {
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
	if err := l.rotateIfNeeded(int64(len(data) + 1)); err != nil {
		return
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(data, '\n'))
}

func (l *Logger) rotateIfNeeded(incoming int64) error {
	if l.maxBytes <= 0 || l.maxBackups <= 0 {
		return nil
	}
	info, err := os.Stat(l.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || info.Size()+incoming <= l.maxBytes {
		return err
	}
	_ = os.Remove(fmt.Sprintf("%s.%d", l.path, l.maxBackups))
	for index := l.maxBackups - 1; index >= 1; index-- {
		oldPath := fmt.Sprintf("%s.%d", l.path, index)
		newPath := fmt.Sprintf("%s.%d", l.path, index+1)
		if err := os.Rename(oldPath, newPath); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.Rename(l.path, l.path+".1")
}
