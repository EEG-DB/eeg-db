package httpapi

import (
	"net"
	"net/http"
	"strings"

	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"github.com/EEG-DB/eeg-db/pkg/requestctx"
)

func requestOperator(r *http.Request) string {
	if p, ok := auth.PrincipalFromContext(r.Context()); ok && p.Username != "" {
		return p.Username
	}
	if v := strings.TrimSpace(r.Header.Get("X-EEGDB-Operator")); v != "" {
		return v
	}
	return "anonymous"
}

func requestAuditDetail(r *http.Request) map[string]interface{} {
	detail := map[string]interface{}{
		"database_id": requestctx.DatabaseID(r.Context()),
		"operator":    requestOperator(r),
		"remote_addr": clientAddress(r),
		"request_id":  requestctx.RequestID(r.Context()),
	}
	if p, ok := auth.PrincipalFromContext(r.Context()); ok {
		detail["user_id"] = p.UserID
		detail["username"] = p.Username
		detail["role"] = string(p.Role)
	}
	if ua := strings.TrimSpace(r.UserAgent()); ua != "" {
		detail["user_agent"] = ua
	}
	return detail
}

func (s *databaseScope) auditRequest(r *http.Request, action audit.Action, studyID string, detail map[string]interface{}) {
	auditDetail := requestAuditDetail(r)
	for k, v := range detail {
		auditDetail[k] = v
	}
	s.services.Audit(audit.Event{Action: action, StudyID: studyID, Detail: auditDetail})
}

func sourceFileFromRequest(r *http.Request, originalName string) *domain.SourceFileMetadata {
	sourceURI := strings.TrimSpace(r.FormValue("source_uri"))
	if sourceURI == "" {
		sourceURI = strings.TrimSpace(r.Header.Get("X-EEGDB-Source"))
	}
	if sourceURI == "" {
		sourceURI = originalName
	}
	return &domain.SourceFileMetadata{
		OriginalName:    originalName,
		SourceURI:       sourceURI,
		ImportedBy:      requestOperator(r),
		SoftwareVersion: domain.EEGDBVersion,
	}
}

func clientAddress(r *http.Request) string {
	if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
		parts := strings.Split(forwarded, ",")
		return strings.TrimSpace(parts[0])
	}
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		return realIP
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
