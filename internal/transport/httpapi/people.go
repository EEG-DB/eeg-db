package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/EEG-DB/eeg-db/internal/application"
	"io"
	"net/http"
	"strings"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"

	"github.com/EEG-DB/eeg-db/pkg/auth"
)

func (s *HTTPServer) registerPersonRoutes(mux *http.ServeMux) {

	const root = "/api/v1/databases/{databaseID}"
	mux.HandleFunc("GET "+root+"/studies/{studyID}/person", s.platformHandler(auth.PermissionRead, (*databaseScope).handlePerson))
	for _, route := range []string{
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
	if !ok || (actor.Role != auth.RoleAdmin && r.Method != http.MethodGet) {
		writeError(w, http.StatusForbidden, "identity registry requires an authenticated administrator")
		return
	}
	ctx := r.Context()
	db := s.services.People()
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
			var link storage.PersonLink
			link, err = db.LookupPerson(ctx, study)
			if err == nil && actor.Role != auth.RoleAdmin && link.PersonID != "" {
				digest := sha256.Sum256([]byte(r.PathValue("databaseID") + ":" + link.PersonID))
				link.PersonID = fmt.Sprintf("subject-%x", digest[:12])
				link.Candidates = nil
			}
			result = link
		} else if strings.HasSuffix(r.Pattern, "/unlink") {
			var input struct {
				Person string `json:"person_id"`
				Reason string `json:"reason"`
			}
			if err = platformBody(w, r, &input); err != nil {
				break
			}
			result, err = db.UnlinkStudy(ctx, study, input.Person, actor.Username, input.Reason)
		} else {
			var input struct {
				storage.Identifier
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
			result, err = db.LinkStudy(ctx, study, actor.Username, input.Identifier)
		}
	case edge != "":
		var input struct {
			Reason string `json:"reason"`
		}
		if r.ContentLength != 0 {
			if err = platformBody(w, r, &input); err != nil {
				break
			}
		}
		err = db.UndoMerge(ctx, edge, actor.Username, application.UndoReason(input.Reason))
		result = map[string]string{"undone": edge}
	case id != "":
		if strings.HasSuffix(r.Pattern, "/studies") {
			result, err = db.PersonStudies(ctx, id)
		} else {
			result, err = application.MergeHistory(ctx, db, id)
		}
	default:
		var res storage.Resolution
		if err = platformBody(w, r, &res); err != nil {
			break
		}
		var key string
		key, err = db.ResolvePeople(ctx, actor.Username, res, strings.HasSuffix(r.Pattern, "/merge"))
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
