package db

import "github.com/eegdb/eegdb/internal/application"

var (
	_ application.HTTPService = (*Services)(nil)
	_ application.TCPService  = (*Services)(nil)

	// DB remains a source-compatible facade while callers migrate to Services.
	_ application.HTTPService = (*DB)(nil)
	_ application.TCPService  = (*DB)(nil)
)
