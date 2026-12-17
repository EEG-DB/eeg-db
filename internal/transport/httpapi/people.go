package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	storage "github.com/EEG-DB/eegdb-storage"
	"github.com/EEG-DB/eeg-db/internal/platform"
	"github.com/EEG-DB/eeg-db/pkg/auth"
)

func (s *HTTPServer) registerPersonRoutes(mux *http.ServeMux) {
	if s.platformDB == nil {
		return
	}
	const root = "/api/v1/databases/{databaseID}"
	for _, route := range []string{
		"GET " + root + "/studies/{studyID}/person",
		"POST " + root + "/studies/{studyID}/person",
		"POST " + root + "/studies/{studyID}/person/unlink",
		"POST " + root + "/persons/merge",
		"POST " + root + "/persons/distinct",
		"POST " + root + "/persons/merges/{mergeID}/undo",
		"GET " + root + "/persons/{personID}/history",
		"GET " + root + "/persons/{personID}/studies",
	} {
		mux.HandleFunc(route, s.platformHandler(auth.PermissionAdmin, (*databaseScope).handlePerson))
	}
}

func platformBody(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(dst) != nil || dec.Decode(new(any)) != io.EOF {
		return storage.InvalidArgument("expected one JSON object with known fields (max 1 MiB)")
	}
	return nil
}

func (s *databaseScope) handlePerson(w http.ResponseWriter, r *http.Request) {
	actor, ok := auth.PrincipalFromContext(r.Context())
	if !ok || actor.Role != auth.RoleAdmin {
		writeError(w, http.StatusForbidden, "identity registry requires an authenticated administrator")
		return
	}
	ctx := r.Context()
	db := s.platformDB
	study, id, edge := r.PathValue("studyID"), r.PathValue("personID"), r.PathValue("mergeID")
	var result any
	var err error
	switch {
	case study != "":
		meta, e := s.services.GetStudyMetadata(ctx, study)
		if e != nil {
			writeServiceError(w, e)
			return
		}
		if r.Method == http.MethodGet {
			result, err = platform.LookupPerson(ctx, db, s.platformKey, study)
		} else if strings.HasSuffix(r.Pattern, "/unlink") {
			var input struct {
				Person string `json:"person_id"`
				Reason string `json:"reason"`
			}
			if err = platformBody(w, r, &input); err != nil {
				break
			}
			result, err = platform.UnlinkStudy(ctx, db, s.platformKey, study, input.Person, actor.Username, input.Reason)
		} else {
			var input struct {
				platform.Identifier
				UsePatientID bool `json:"use_patient_id"`
			}
			if err = platformBody(w, r, &input); err != nil {
				break
			}
			if input.UsePatientID {
				if input.Value != "" {
					err = storage.InvalidArgument("choose one identifier source")
					break
				}
				input.Value = meta.PatientID
				switch strings.ToLower(strings.TrimSpace(input.Value)) {
				case "", "x", "unknown", "none", "n/a", "na", "anonymous", "anon", "-", "未提供", "未知":
					err = storage.InvalidArgument("patient_id missing or a placeholder, supply a verified identifier")
				}
				if err != nil {
					break
				}
			}
			result, err = platform.LinkStudy(ctx, db, s.platformKey, study, actor.Username, input.Identifier)
		}
	case edge != "":
		err = platform.UndoMerge(ctx, db, edge, actor.Username)
		result = map[string]string{"undone": edge}
	case id != "":
		if strings.HasSuffix(r.Pattern, "/studies") {
			result, err = platform.PersonStudies(ctx, db, s.platformKey, id)
		} else {
			result, err = platform.PersonHistory(ctx, db, id)
		}
	default:
		var res platform.Resolution
		if err = platformBody(w, r, &res); err != nil {
			break
		}
		var key string
		key, err = platform.ResolvePeople(ctx, db, actor.Username, res, strings.HasSuffix(r.Pattern, "/merge"))
		result = map[string]string{"merge_id": key}
	}
	if err != nil {
		writeServiceError(w, err)
		return
	}
	s.auditRequest(r, "person_registry", study, map[string]any{"operation": r.Pattern})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, result)
}
