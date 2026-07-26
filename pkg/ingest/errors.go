package ingest

import (
	"fmt"

	"github.com/eegdb/eegdb/pkg/domain"
)

// IncompleteError reports a resumable import failure.
type IncompleteError struct {
	Study *domain.Study
	JobID string
	Cause error
}

func (e *IncompleteError) Error() string {
	return fmt.Sprintf("import incomplete (resume_job_id=%s): %v", e.JobID, e.Cause)
}

func (e *IncompleteError) Unwrap() error { return e.Cause }
