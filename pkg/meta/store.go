package meta

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/eegdb/eegdb/pkg/common"
)

// Store manages Study persistence using simple JSON files (P0)
// Each study is stored as a separate JSON file: {basePath}/{studyID}.json
type Store struct {
	basePath string
	mu       sync.RWMutex
	studies  map[string]*common.Study // in-memory cache
}

// NewStore creates a new study store
func NewStore(basePath string) (*Store, error) {
	if err := os.MkdirAll(basePath, 0755); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}

	s := &Store{
		basePath: basePath,
		studies:  make(map[string]*common.Study),
	}

	// Load existing studies
	if err := s.loadAll(); err != nil {
		return nil, fmt.Errorf("load studies: %w", err)
	}

	return s, nil
}

// Create creates a new study
func (s *Store) Create(study *common.Study) error {
	if study.StudyID == "" {
		return fmt.Errorf("study ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.studies[study.StudyID]; exists {
		return fmt.Errorf("study %s already exists", study.StudyID)
	}

	if err := s.save(study); err != nil {
		return err
	}

	s.studies[study.StudyID] = study
	return nil
}

// Get retrieves a study by ID
func (s *Store) Get(studyID string) (*common.Study, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	study, ok := s.studies[studyID]
	if !ok {
		return nil, fmt.Errorf("study %s not found", studyID)
	}

	// Return a copy to prevent external mutation
	copy := *study
	return &copy, nil
}

// Update updates an existing study
func (s *Store) Update(study *common.Study) error {
	if study.StudyID == "" {
		return fmt.Errorf("study ID is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.studies[study.StudyID]; !exists {
		return fmt.Errorf("study %s not found", study.StudyID)
	}

	if err := s.save(study); err != nil {
		return err
	}

	s.studies[study.StudyID] = study
	return nil
}

// Delete removes a study
func (s *Store) Delete(studyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := s.studyPath(studyID)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove study file: %w", err)
	}

	delete(s.studies, studyID)
	return nil
}

// List returns all study IDs
func (s *Store) List() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ids := make([]string, 0, len(s.studies))
	for id := range s.studies {
		ids = append(ids, id)
	}
	return ids
}

// AddSSTableRef adds an SSTable reference to a study
func (s *Store) AddSSTableRef(studyID string, ref common.SSTableRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	study, ok := s.studies[studyID]
	if !ok {
		return fmt.Errorf("study %s not found", studyID)
	}

	study.SSTableFiles = append(study.SSTableFiles, ref)
	return s.save(study)
}

// GetAll returns a copy of all studies
func (s *Store) GetAll() []*common.Study {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]*common.Study, 0, len(s.studies))
	for _, study := range s.studies {
		copy := *study
		result = append(result, &copy)
	}
	return result
}

// Count returns number of studies
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.studies)
}

func (s *Store) studyPath(studyID string) string {
	// Sanitize study ID for filesystem
	safeID := strings.ReplaceAll(studyID, "/", "_")
	safeID = strings.ReplaceAll(safeID, "\\", "_")
	return filepath.Join(s.basePath, safeID+".json")
}

func (s *Store) save(study *common.Study) error {
	path := s.studyPath(study.StudyID)
	data, err := json.MarshalIndent(study, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal study: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("write study file: %w", err)
	}

	return nil
}

func (s *Store) loadAll() error {
	entries, err := os.ReadDir(s.basePath)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		path := filepath.Join(s.basePath, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue // Skip unreadable files
		}

		var study common.Study
		if err := json.Unmarshal(data, &study); err != nil {
			continue // Skip invalid files
		}

		s.studies[study.StudyID] = &study
	}

	return nil
}
