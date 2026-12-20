package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	domain "github.com/EEG-DB/eegdb-storage"
)

const annotationRoot = "/api/v1/databases/{databaseID}/studies/{studyID}/"

func (s *HTTPServer) registerAnnotationRoutes(mux *http.ServeMux) {
	if s.platformDB == nil {
		return
	}
	s.registerReviewRoutes(mux)
	const sets = annotationRoot + "annotation-sets"
	s.annotationRoute(mux, "POST "+sets, auth.PermissionWrite, "create_annotation_set", http.StatusCreated, createAnnotationSet)
	s.annotationRoute(mux, "GET "+sets, auth.PermissionRead, "list_annotation_versions", http.StatusOK, annotationHistory)
	s.annotationRoute(mux, "GET "+sets+"/{setID}", auth.PermissionRead, "get_annotation_version", http.StatusOK, getAnnotationVersion)
	s.annotationRoute(mux, "POST "+sets+"/{setID}/revisions", auth.PermissionWrite, "revise_annotation_set", http.StatusCreated, reviseAnnotationSet)
	s.annotationRoute(mux, "POST "+sets+"/{setID}/publish", auth.PermissionWrite, "publish_annotation_set", http.StatusOK, publishAnnotationSet)
}

type annotationEndpoint func(platform.AnnotationStore, *http.Request) (any, error)

func (s *HTTPServer) annotationRoute(mux *http.ServeMux, pattern string, permission auth.Permission, action audit.Action, status int, endpoint annotationEndpoint) {
	mux.HandleFunc(pattern, s.platformHandler(permission, func(scope *databaseScope, w http.ResponseWriter, r *http.Request) {
		// Anonymous requests and caller-supplied operator headers cannot establish ownership.
		actor, ok := auth.PrincipalFromContext(r.Context())
		if !ok || actor.Username == "" {
			writeError(w, http.StatusUnauthorized, "annotations require an authenticated account")
			return
		}
		studyID := r.PathValue("studyID")
		study, err := scope.services.GetStudyMetadata(r.Context(), studyID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		store := platform.AnnotationStore{Storage: scope.services.AnnotationService, DB: s.platformDB, Database: scope.platformKey, StudyID: studyID, Actor: actor.Username, Channels: study.Channels}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
		result, err := endpoint(store, r)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		detail := map[string]interface{}{"set_id": r.PathValue("setID"), "task_id": r.PathValue("taskID")}
		switch record := result.(type) {
		case platform.AnnotationVersion:
			detail["set_id"], detail["revision"] = record.SetID, record.Revision
		case platform.ReviewTask:
			detail["task_id"] = record.ID
		}
		scope.auditRequest(r, action, studyID, detail)
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, status, result)
	}))
}

func annotationBody(r *http.Request, dest any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	err := dec.Decode(dest)
	if err == nil {
		err = dec.Decode(new(any))
		if errors.Is(err, io.EOF) {
			return nil
		}
	}
	var large *http.MaxBytesError
	if errors.As(err, &large) {
		return domain.LimitExceeded("annotation request exceeds 8 MiB")
	}
	return domain.InvalidArgument("expected one JSON object with valid annotation fields")
}

func createAnnotationSet(a platform.AnnotationStore, r *http.Request) (any, error) {
	var body struct {
		Name   string           `json:"name"`
		Labels []platform.Label `json:"labels"`
	}
	if err := annotationBody(r, &body); err != nil {
		return nil, err
	}
	return a.Create(r.Context(), body.Name, body.Labels)
}

func annotationHistory(a platform.AnnotationStore, r *http.Request) (any, error) {
	versions, err := a.History(r.Context(), r.URL.Query().Get("set_id"))
	return map[string]any{"versions": versions}, err
}

func getAnnotationVersion(a platform.AnnotationStore, r *http.Request) (any, error) {
	var revision int64
	if q := r.URL.Query(); q.Has("revision") {
		n, err := strconv.ParseInt(q.Get("revision"), 10, 64)
		if err != nil || n <= 0 {
			return nil, domain.InvalidArgument("invalid revision")
		}
		revision = n
	}
	return a.Version(r.Context(), r.PathValue("setID"), revision)
}

func reviseAnnotationSet(a platform.AnnotationStore, r *http.Request) (any, error) {
	var body struct {
		Base   int64            `json:"base_revision"`
		Labels []platform.Label `json:"labels"`
	}
	if err := annotationBody(r, &body); err != nil {
		return nil, err
	}
	return a.Revise(r.Context(), r.PathValue("setID"), body.Base, body.Labels)
}

func publishAnnotationSet(a platform.AnnotationStore, r *http.Request) (any, error) {
	var body struct {
		Revision int64 `json:"revision"`
	}
	if err := annotationBody(r, &body); err != nil {
		return nil, err
	}
	return a.Publish(r.Context(), r.PathValue("setID"), body.Revision)
}
