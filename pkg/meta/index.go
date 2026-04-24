package meta

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/eegdb/eegdb/pkg/common"
)

var indexLogger = common.NewDefaultLogger("meta.index")

// Index provides inverted index for Study attributes
type Index struct {
	mu         sync.RWMutex
	postings   map[string]map[string]struct{} // "key=value" -> set of studyIDs
	studyAttrs map[string]map[string]string   // studyID -> {key: value}
}

// NewIndex creates a new attribute index
func NewIndex() *Index {
	return &Index{
		postings:   make(map[string]map[string]struct{}),
		studyAttrs: make(map[string]map[string]string),
	}
}

// IndexStudy adds or updates a study in the index
func (idx *Index) IndexStudy(study *common.Study) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	studyID := study.StudyID
	attrs := study.Attributes.ToMap()

	// Remove old attributes if study was previously indexed
	if oldAttrs, ok := idx.studyAttrs[studyID]; ok {
		for k, v := range oldAttrs {
			key := postingKey(k, v)
			if set, ok := idx.postings[key]; ok {
				delete(set, studyID)
				if len(set) == 0 {
					delete(idx.postings, key)
				}
			}
		}
	}

	// Store new attributes
	idx.studyAttrs[studyID] = attrs

	// Add to postings
	for k, v := range attrs {
		key := postingKey(k, v)
		if idx.postings[key] == nil {
			idx.postings[key] = make(map[string]struct{})
		}
		idx.postings[key][studyID] = struct{}{}
	}

	indexLogger.Debugf("study indexed: %s (attrs=%d)", studyID, len(attrs))
}

// RemoveStudy removes a study from the index
func (idx *Index) RemoveStudy(studyID string) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	if oldAttrs, ok := idx.studyAttrs[studyID]; ok {
		for k, v := range oldAttrs {
			key := postingKey(k, v)
			if set, ok := idx.postings[key]; ok {
				delete(set, studyID)
				if len(set) == 0 {
					delete(idx.postings, key)
				}
			}
		}
		delete(idx.studyAttrs, studyID)
	}
	indexLogger.Debugf("study removed from index: %s", studyID)
}

// FindStudies returns study IDs matching ALL given attributes (AND semantics)
func (idx *Index) FindStudies(attrs map[string]string) []string {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	if len(attrs) == 0 {
		return nil
	}

	var result map[string]struct{}
	first := true

	for k, v := range attrs {
		key := postingKey(k, v)
		set, ok := idx.postings[key]
		if !ok {
			return nil // No matches for this attribute
		}

		if first {
			result = make(map[string]struct{})
			for id := range set {
				result[id] = struct{}{}
			}
			first = false
		} else {
			// Intersection
			for id := range result {
				if _, ok := set[id]; !ok {
					delete(result, id)
				}
			}
		}

		if len(result) == 0 {
			return nil
		}
	}

	// Convert to sorted slice for determinism
	ids := make([]string, 0, len(result))
	for id := range result {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// FindStudiesByAttr finds studies by a single attribute
func (idx *Index) FindStudiesByAttr(key, value string) []string {
	return idx.FindStudies(map[string]string{key: value})
}

// GetStudyAttrs returns the indexed attributes for a study
func (idx *Index) GetStudyAttrs(studyID string) (map[string]string, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	attrs, ok := idx.studyAttrs[studyID]
	if !ok {
		return nil, false
	}

	// Return copy
	copy := make(map[string]string, len(attrs))
	for k, v := range attrs {
		copy[k] = v
	}
	return copy, true
}

// Rebuild rebuilds the index from a list of studies
func (idx *Index) Rebuild(studies []*common.Study) {
	idx.mu.Lock()
	defer idx.mu.Unlock()

	idx.postings = make(map[string]map[string]struct{})
	idx.studyAttrs = make(map[string]map[string]string)

	for _, study := range studies {
		studyID := study.StudyID
		attrs := study.Attributes.ToMap()
		idx.studyAttrs[studyID] = attrs

		for k, v := range attrs {
			key := postingKey(k, v)
			if idx.postings[key] == nil {
				idx.postings[key] = make(map[string]struct{})
			}
			idx.postings[key][studyID] = struct{}{}
		}
	}

	indexLogger.Infof("index rebuilt: %d studies, %d postings", len(idx.studyAttrs), len(idx.postings))
}

// Stats returns index statistics
func (idx *Index) Stats() map[string]interface{} {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	return map[string]interface{}{
		"num_studies":  len(idx.studyAttrs),
		"num_postings": len(idx.postings),
	}
}

func postingKey(key, value string) string {
	return key + "=" + value
}

// ValidateAttrKey checks if an attribute key is valid
func ValidateAttrKey(key string) error {
	if key == "" {
		return fmt.Errorf("attribute key cannot be empty")
	}
	if strings.Contains(key, "=") {
		return fmt.Errorf("attribute key cannot contain '='")
	}
	return nil
}
