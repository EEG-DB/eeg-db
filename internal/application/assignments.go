package application

import (
	"context"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	domain "github.com/EEG-DB/eegdb-storage/pkg/storage"
)

func ValidateAnnotators(ctx context.Context, resolver DatabaseServiceResolver, database string, annotators []string) error {
	// Resolve assignments against the live grant list. Never return usernames
	// or permissions from the account directory to the caller.
	lease, err := resolver.AcquireProcess()
	if err != nil {
		return domain.Busy("cannot check assignments")
	}
	defer lease.Release()
	svc := lease.Services.AuthService
	if svc == nil || !svc.Enabled() {
		return domain.Busy("account directory unavailable")
	}
	users, err := svc.ListUsers(ctx)
	if err != nil {
		return domain.Busy("cannot check assignments")
	}
	writers := make(map[string]bool)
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
	for _, name := range annotators {
		if !writers[name] {
			return domain.InvalidArgument("all assignees must be active database writers")
		}
	}
	return nil
}
