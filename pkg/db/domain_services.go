package db

import (
	"context"
	"log/slog"
	"sync"

	"github.com/eegdb/eegdb/pkg/domain"
	"github.com/eegdb/eegdb/pkg/engine"
	"github.com/eegdb/eegdb/pkg/ingest"
	"github.com/eegdb/eegdb/pkg/meta"
)

// Events owns event persistence and derived trial queries.
type Events struct {
	store *meta.Store
}

// Events returns the event service associated with this Database.
func (db *Database) Events() *Events {
	return db.events
}

// Quality owns quality annotations, scoring, and detector execution.
type Quality struct {
	store               *meta.Store
	operationMu         *sync.RWMutex
	queryChannelByIndex func(context.Context, string, uint16, uint64, uint64) ([]int16, error)
	events              *Events
	audit               func(string, string, map[string]interface{})
}

// Quality returns the quality service associated with this Database.
func (db *Database) Quality() *Quality {
	return db.quality
}

// Imports owns file ingestion and resumable import jobs.
type Imports struct {
	dataDir     string
	store       *meta.Store
	memtables   *engine.MemTableManager
	importer    *ingest.EDFImporter
	logger      *slog.Logger
	operationMu *sync.RWMutex
	createStudy func(context.Context, *domain.Study) error
	audit       func(string, string, map[string]interface{})
}

// Imports returns the ingestion service associated with this Database.
func (db *Database) Imports() *Imports {
	return db.imports
}
