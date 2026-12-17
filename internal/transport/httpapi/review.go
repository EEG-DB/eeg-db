package httpapi

import (
	"net/http"

	domain "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/requestctx"
)

func (s *HTTPServer) registerReviewRoutes(mux *http.ServeMux) {
	const tasks = annotationRoot + "annotation-tasks"
	s.annotationRoute(mux, "POST "+tasks, auth.PermissionWrite, "create_annotation_task", http.StatusCreated, s.createAnnotationTask)
	s.annotationRoute(mux, "GET "+tasks, auth.PermissionRead, "list_annotation_tasks", http.StatusOK, listAnnotationTasks)
	s.annotationRoute(mux, "GET "+tasks+"/{taskID}", auth.PermissionRead, "get_annotation_task", http.StatusOK, getAnnotationTask)
	s.annotationRoute(mux, "POST "+tasks+"/{taskID}/submit", auth.PermissionWrite, "submit_annotation_task", http.StatusCreated, submitAnnotationTask)
	s.annotationRoute(mux, "POST "+tasks+"/{taskID}/review", auth.PermissionWrite, "review_annotation_task", http.StatusOK, reviewAnnotationTask)
	s.annotationRoute(mux, "POST "+tasks+"/{taskID}/publish", auth.PermissionWrite, "publish_consensus", http.StatusCreated, publishConsensus)
}

func (s *HTTPServer) createAnnotationTask(a platform.AnnotationStore, r *http.Request) (any, error) {
	var body struct {
		Name       string   `json:"name"`
		Annotators []string `json:"annotators"`
	}
	if err := annotationBody(r, &body); err != nil {
		return nil, err
	}
	// Resolve assignments against the live grant list. Never return usernames
	// or permissions from the account directory to the caller.
	lease, err := s.serviceResolver.AcquireProcess()
	if err != nil {
		return nil, domain.Busy("cannot check assignments")
	}
	defer lease.Release()
	svc := lease.Services.AuthService
	if svc == nil || !svc.Enabled() {
		return nil, domain.Busy("account directory unavailable")
	}
	users, err := svc.ListUsers(r.Context())
	if err != nil {
		return nil, domain.Busy("cannot check assignments")
	}
	writers := make(map[string]bool)
	database := requestctx.DatabaseID(r.Context())
	for _, u := range users {
		if u.DisabledAt != nil {
			continue
		}
		if u.IsAdmin {
			writers[u.Username] = true
			continue
		}
		for _, grant := range u.Permissions {
			if grant.DatabaseID == database && auth.Allows(grant.Permission, auth.PermissionWrite) {
				writers[u.Username] = true
			}
		}
	}
	for _, name := range body.Annotators {
		if !writers[name] {
			return nil, domain.InvalidArgument("all assignees must be active database writers")
		}
	}
	return a.CreateTask(r.Context(), body.Name, body.Annotators)
}

func listAnnotationTasks(a platform.AnnotationStore, r *http.Request) (any, error) {
	tasks, err := a.Tasks(r.Context())
	return map[string]any{"tasks": tasks}, err
}

func getAnnotationTask(a platform.AnnotationStore, r *http.Request) (any, error) {
	return a.Task(r.Context(), r.PathValue("taskID"))
}

func submitAnnotationTask(a platform.AnnotationStore, r *http.Request) (any, error) {
	var body struct {
		Labels []platform.Label `json:"labels"`
	}
	if err := annotationBody(r, &body); err != nil {
		return nil, err
	}
	return a.SubmitLabels(r.Context(), r.PathValue("taskID"), body.Labels)
}

func reviewAnnotationTask(a platform.AnnotationStore, r *http.Request) (any, error) {
	var body struct {
		Note   string           `json:"note"`
		Labels []platform.Label `json:"labels"`
	}
	if err := annotationBody(r, &body); err != nil {
		return nil, err
	}
	return a.ReviewLabels(r.Context(), r.PathValue("taskID"), body.Note, body.Labels)
}

func publishConsensus(a platform.AnnotationStore, r *http.Request) (any, error) {
	if r.ContentLength != 0 {
		if err := annotationBody(r, &struct{}{}); err != nil {
			return nil, err
		}
	}
	return a.PublishConsensus(r.Context(), r.PathValue("taskID"))
}
