package db

import "github.com/eegdb/eegdb/internal/application"

var (
	_ application.HTTPService = (*DB)(nil)
	_ application.TCPService  = (*DB)(nil)
)
