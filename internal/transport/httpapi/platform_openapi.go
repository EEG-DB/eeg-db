package httpapi

import (
	"github.com/EEG-DB/eeg-db/internal/application"
	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

type mergeHistoryEntry = application.Merge

// The registry and annotation handlers dispatch several operations. Swaggo
// reads one operation per function, so these methods describe the public wire
// shapes while routing and permission checks stay in the actual handlers.
type platformAPI struct{}

type linkPersonRequest struct {
	Issuer       string `json:"issuer" binding:"required" example:"site-A"`
	Identifier   string `json:"identifier,omitempty"`
	UsePatientID bool   `json:"use_patient_id,omitempty"`
	MatchHint    string `json:"match_hint,omitempty"`
}

type unlinkPersonRequest struct {
	PersonID string `json:"person_id" binding:"required"`
	Reason   string `json:"reason" binding:"required"`
}

type personDecision struct {
	PersonID string `json:"person_id" binding:"required"`
	OtherID  string `json:"other_id" binding:"required"`
	Reason   string `json:"reason" binding:"required"`
}

type mergeResult struct {
	MergeID string `json:"merge_id"`
}

type undoResult struct {
	Undone string `json:"undone"`
}

type duplicateCheckRequest struct {
	StudyIDs []string `json:"study_ids" binding:"required" example:"study-a,study-b"`
	Mode     string   `json:"mode,omitempty" enums:"file,signal,both" default:"both"`
}

// Both endpoints are relative to the recording start. Equal endpoints mark
// a point, and intervals have an exclusive end.
type annotationLabel struct {
	storage.Annotation
	Text       string   `json:"label" binding:"required" example:"stimulus"`
	StartUS    int64    `json:"start_us" binding:"required" minimum:"0" example:"1000000"`
	EndUS      int64    `json:"end_us" binding:"required" minimum:"0" example:"1200000"`
	Confidence *float64 `json:"confidence,omitempty" minimum:"0" maximum:"1"`
}

type createSetRequest struct {
	Layer  *storage.AnnotationLayer `json:"layer,omitempty"`
	Name   string                   `json:"name" binding:"required"`
	Labels []annotationLabel        `json:"labels" binding:"required"`
}

type reviseSetRequest struct {
	BaseRevision int64             `json:"base_revision" binding:"required" minimum:"1"`
	Labels       []annotationLabel `json:"labels" binding:"required"`
}

type publishSetRequest struct {
	Revision int64 `json:"revision" binding:"required" minimum:"1"`
}

type createTaskRequest struct {
	Name       string   `json:"name" binding:"required"`
	Annotators []string `json:"annotators" binding:"required" example:"annotator-a,annotator-b"`
}

type submitTaskRequest struct {
	Labels []annotationLabel `json:"labels" binding:"required"`
}

type reviewTaskRequest struct {
	Note   string            `json:"note" binding:"required"`
	Labels []annotationLabel `json:"labels" binding:"required"`
}

// Stored label lists are json.RawMessage. The HTTP response contains typed
// JSON arrays, including empty arrays for explicitly reviewed negative cases.
type annotationVersion struct {
	storage.AnnotationVersion
	Labels []annotationLabel `json:"labels,omitempty"`
}

type annotationVersions struct {
	Versions []annotationVersion `json:"versions"`
}

type annotationSubmission struct {
	storage.Submission
	Labels []annotationLabel `json:"labels,omitempty"`
}

type annotationTask struct {
	ID          string                 `json:"task_id"`
	Name        string                 `json:"name"`
	Reviewer    string                 `json:"reviewer"`
	Status      string                 `json:"status" enums:"collecting,ready,reviewed,published"`
	CreatedAt   string                 `json:"created_at"`
	Submissions []annotationSubmission `json:"submissions,omitempty"`
	ReviewedAt  string                 `json:"reviewed_at,omitempty"`
	Note        string                 `json:"note,omitempty"`
	Consensus   []annotationLabel      `json:"consensus,omitempty"`
	SetID       string                 `json:"set_id,omitempty"`
	Revision    int64                  `json:"revision,omitempty"`
}

type annotationTasks struct {
	Tasks []annotationTask `json:"tasks"`
}

type datasetMember struct {
	storage.Member
	Labels []annotationLabel `json:"labels"`
}

type datasetManifest struct {
	storage.DatasetSummary
	Seed               int64           `json:"seed"`
	Weights            []int           `json:"weights"`
	FingerprintVersion string          `json:"fingerprint_version"`
	Members            []datasetMember `json:"members"`
}

// @Summary Get the current person assignment for a study
// @Description Database administrators can inspect unresolved candidates without retrieving the original identifier.
// @Tags people
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Success 200 {object} storage.PersonLink
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/person [get]
func (platformAPI) getPerson() {}

// @Summary Link a study to a verified identifier
// @Description Database administrators supply an issuer and either an identifier or use_patient_id=true. A match hint can flag candidates for review.
// @Tags people
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param request body linkPersonRequest true "Identifier source and optional matching hint"
// @Success 200 {object} storage.PersonLink
// @Failure 400,401,403,404,409 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/person [post]
func (platformAPI) linkPerson() {}

// @Summary Remove an incorrect study assignment
// @Description Database administrators must supply the current person ID and a reason.
// @Tags people
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param request body unlinkPersonRequest true "Current assignment and correction reason"
// @Success 200 {object} storage.PersonLink
// @Failure 400,401,403,404,409 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/person/unlink [post]
func (platformAPI) unlinkPerson() {}

// @Summary Merge two reviewed person records
// @Description Database administrators retain person_id and merge other_id into it. Save the returned merge_id for undo.
// @Tags people
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param request body personDecision true "Person IDs and reason for the merge"
// @Success 200 {object} mergeResult
// @Failure 400,401,403,404,409 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/persons/merge [post]
func (platformAPI) mergePeople() {}

// @Summary Mark two person records as distinct
// @Description Database administrators can dismiss an incorrect candidate match. The returned merge_id is empty.
// @Tags people
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param request body personDecision true "Person IDs and reason for separating them"
// @Success 200 {object} mergeResult
// @Failure 400,401,403,404,409 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/persons/distinct [post]
func (platformAPI) distinctPeople() {}

// @Summary Undo an active merge
// @Description Database administrators can restore the original assignments.
// @Tags people
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param mergeID path string true "Merge ID"
// @Success 200 {object} undoResult
// @Failure 400,401,403,404,409 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/persons/merges/{mergeID}/undo [post]
func (platformAPI) undoMerge() {}

// @Summary List merge decisions involving a person
// @Description Database administrators can inspect the operator, reason and undo history.
// @Tags people
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param personID path string true "Person ID"
// @Success 200 {array} mergeHistoryEntry
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/persons/{personID}/history [get]
func (platformAPI) personHistory() {}

// @Summary List study IDs linked to a person
// @Description Database administrators see assignments in the selected database, including active merges.
// @Tags people
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param personID path string true "Person ID"
// @Success 200 {array} string
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/persons/{personID}/studies [get]
func (platformAPI) personStudies() {}

// @Summary Compare source files and exact signal recordings
// @Description Requires read permission. File mode checks declared source digests. Signal mode hashes calibrated channel definitions, indexed gaps and digital samples. Empty signals are excluded from duplicate groups.
// @Tags duplicates
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param request body duplicateCheckRequest true "One to 32 distinct study IDs and comparison mode"
// @Success 200 {object} application.DuplicateReport
// @Failure 400,401,403,404,409,413,429,503 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/duplicates/check [post]
func (platformAPI) checkDuplicates() {}

// @Summary Create a private annotation set
// @Description Writers supply labels in microseconds relative to recording start. Equal endpoints mark a point. Omit channel_id for a study-wide label.
// @Tags annotations
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param request body createSetRequest true "Set name and complete label array"
// @Success 201 {object} annotationVersion
// @Failure 400,401,403,404,409,413 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-sets [post]
func (platformAPI) createSet() {}

// @Summary List visible annotation revisions
// @Description Returns revision metadata without labels. Readers can see published revisions and their own drafts.
// @Tags annotations
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param set_id query string false "Limit results to one annotation set"
// @Success 200 {object} annotationVersions
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-sets [get]
func (platformAPI) listSets() {}

// @Summary Read an annotation revision
// @Description Omit revision to read the latest visible version. Only the owner can read drafts.
// @Tags annotations
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param setID path string true "Annotation set ID"
// @Param revision query integer false "Exact positive revision" minimum(1)
// @Success 200 {object} annotationVersion
// @Failure 400,401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-sets/{setID} [get]
func (platformAPI) getSet() {}

// @Summary Save a new private revision
// @Description The owner supplies all labels and the current base_revision. A stale base returns 409.
// @Tags annotations
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param setID path string true "Annotation set ID"
// @Param request body reviseSetRequest true "Current revision and full replacement label array"
// @Success 201 {object} annotationVersion
// @Failure 400,401,403,404,409,413 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-sets/{setID}/revisions [post]
func (platformAPI) reviseSet() {}

// @Summary Publish a specific annotation revision
// @Description Only the owner may publish the latest unpublished revision.
// @Tags annotations
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param setID path string true "Annotation set ID"
// @Param request body publishSetRequest true "Exact revision to publish"
// @Success 200 {object} annotationVersion
// @Failure 400,401,403,404,409,413 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-sets/{setID}/publish [post]
func (platformAPI) publishSet() {}

// @Summary Assign a blinded annotation task
// @Description The creator reviews the task. Assign at least two other distinct accounts with write access to this database.
// @Tags annotation tasks
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param request body createTaskRequest true "Task name and annotator usernames"
// @Success 201 {object} annotationTask
// @Failure 400,401,403,404,413,503 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-tasks [post]
func (platformAPI) createTask() {}

// @Summary List annotation tasks assigned to the caller
// @Description Includes tasks where the caller is the reviewer or an annotator.
// @Tags annotation tasks
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Success 200 {object} annotationTasks
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-tasks [get]
func (platformAPI) listTasks() {}

// @Summary Read task status and visible submissions
// @Description Annotators see only their own work. The reviewer can inspect labels after all annotators have submitted.
// @Tags annotation tasks
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param taskID path string true "Annotation task ID"
// @Success 200 {object} annotationTask
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-tasks/{taskID} [get]
func (platformAPI) getTask() {}

// @Summary Submit labels for an assigned task
// @Description Each assigned annotator can submit one label array.
// @Tags annotation tasks
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param taskID path string true "Annotation task ID"
// @Param request body submitTaskRequest true "Labels in recording-relative microseconds"
// @Success 201 {object} annotationSubmission
// @Failure 400,401,403,404,409,413 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-tasks/{taskID}/submit [post]
func (platformAPI) submitTask() {}

// @Summary Record the reviewer decision
// @Description After all submissions arrive, the task creator records a note and the agreed labels. An empty array records no matching intervals.
// @Tags annotation tasks
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param taskID path string true "Annotation task ID"
// @Param request body reviewTaskRequest true "Review note and consensus labels"
// @Success 200 {object} annotationTask
// @Failure 400,401,403,404,409,413 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-tasks/{taskID}/review [post]
func (platformAPI) reviewTask() {}

// @Summary Publish the reviewed consensus as an annotation set
// @Description Only the reviewer can publish. Individual submissions stay private.
// @Tags annotation tasks
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param studyID path string true "Study ID"
// @Param taskID path string true "Annotation task ID"
// @Success 201 {object} annotationVersion
// @Failure 400,401,403,404,409,413 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/studies/{studyID}/annotation-tasks/{taskID}/publish [post]
func (platformAPI) publishTask() {}

// @Summary Freeze a dataset version and its subject splits
// @Description Requires write access and resolved person assignments. Specify both set_id and revision for published labels. Relative train, validation and test weights default to 80, 10 and 10. Duplicate files or signals return 409.
// @Tags datasets
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param request body storage.DatasetRequest true "Dataset name, version, members with explicit splits and optional provenance"
// @Success 201 {object} datasetManifest
// @Failure 400,401,403,404,409,413,429,503 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/datasets [post]
func (platformAPI) freezeDataset() {}

// @Summary List frozen dataset versions
// @Description Returns snapshots from this database in reverse publication order.
// @Tags datasets
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Success 200 {array} storage.DatasetSummary
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/datasets [get]
func (platformAPI) listDatasets() {}

// @Summary Read a frozen dataset manifest
// @Description Returns splits, channel definitions, fingerprints and pinned labels. Pass snapshot_id to the windows endpoint to read the archived samples.
// @Tags datasets
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param snapshotID path string true "Snapshot ID"
// @Success 200 {object} datasetManifest
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/datasets/{snapshotID} [get]
func (platformAPI) getDataset() {}

// @Summary Check a frozen split against current person assignments
// @Description Reports unresolved assignments, changes and cross-split overlaps without modifying the dataset.
// @Tags datasets
// @Security BearerAuth
// @Produce json
// @Param databaseID path string true "Database ID"
// @Param snapshotID path string true "Snapshot ID"
// @Success 200 {object} storage.LeakageReport
// @Failure 401,403,404 {object} map[string]string
// @Router /api/v1/databases/{databaseID}/datasets/{snapshotID}/check [get]
func (platformAPI) checkDataset() {}
