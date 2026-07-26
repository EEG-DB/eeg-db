package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/internal/bootstrap"
	"github.com/eegdb/eegdb/pkg/auth"
	"github.com/eegdb/eegdb/pkg/config"
	"github.com/eegdb/eegdb/pkg/db"
	"github.com/eegdb/eegdb/pkg/logging"
)

func runAuthCLI(cfg config.Config, logFiles *logging.Manager, createName, role string, list bool, revokeID int64) error {
	dbOpts, err := bootstrap.DBOptions(cfg)
	if err != nil {
		return err
	}
	dbOpts.FlushInterval = 0
	dbOpts.GCInterval = 0
	dbOpts.CompactionInterval = 0
	dbOpts.AuditLogger = logFiles.AuditLogger()
	d, err := db.Open(dbOpts)
	if err != nil {
		return err
	}
	defer d.Close()
	svc := d.Runtime().Auth()
	if createName != "" {
		plain, rec, err := svc.CreateToken(context.Background(), createName, auth.Role(role))
		if err != nil {
			return err
		}
		fmt.Printf("Token created (save this secret; it cannot be retrieved again):\n")
		fmt.Printf("  id:    %d\n", rec.ID)
		fmt.Printf("  name:  %s\n", rec.Name)
		fmt.Printf("  role:  %s\n", rec.Role)
		fmt.Printf("  token: %s\n", plain)
		return nil
	}
	if list {
		tokens, err := svc.ListTokens(context.Background())
		if err != nil {
			return err
		}
		for _, t := range tokens {
			rev := ""
			if t.RevokedAt != nil {
				rev = " revoked"
			}
			fmt.Printf("%d\t%s\t%s%s\t%s\n", t.ID, t.Name, t.Role, rev, t.CreatedAt.Format("2006-01-02"))
		}
		return nil
	}
	if revokeID > 0 {
		return svc.RevokeByID(context.Background(), revokeID)
	}
	return fmt.Errorf("no auth command specified")
}
