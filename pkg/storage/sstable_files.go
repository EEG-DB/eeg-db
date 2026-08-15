package storage

import (
	"errors"
	"os"

	"github.com/eegdb/eegdb/pkg/sstable"
)

// SSTableFileState describes the physical state of an SSTable path.
type SSTableFileState uint8

const (
	SSTableFileMissing SSTableFileState = iota
	SSTableFileActive
	SSTableFileTombstoned
)

// SSTableFileStore owns filesystem-level SSTable lifecycle operations. Database
// services coordinate metadata transactions and delegate physical file changes
// here.
type SSTableFileStore struct{}

// Exists reports whether a path currently names a local SSTable file.
func (SSTableFileStore) Exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Size returns the physical size of a local SSTable.
func (SSTableFileStore) Size(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// State returns the current physical state of path.
func (SSTableFileStore) State(path string) (SSTableFileState, error) {
	tombstoned, err := sstable.IsTombstone(path)
	if errors.Is(err, os.ErrNotExist) {
		return SSTableFileMissing, nil
	}
	if err != nil {
		return SSTableFileMissing, err
	}
	if tombstoned {
		return SSTableFileTombstoned, nil
	}
	return SSTableFileActive, nil
}

// Open opens an active SSTable for reading.
func (SSTableFileStore) Open(path string) (*sstable.Reader, error) {
	return sstable.NewReader(path)
}

// Retire marks an SSTable as unavailable while leaving physical deletion to GC.
func (SSTableFileStore) Retire(path string) error {
	return sstable.MarkTombstone(path)
}

// Remove physically removes an SSTable. Missing paths are treated as already
// removed so cleanup operations remain idempotent.
func (SSTableFileStore) Remove(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
