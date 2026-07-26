package main

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb/pkg/auth"
)

type tokenCommandService interface {
	CreateToken(ctx context.Context, name string, role auth.Role) (string, auth.TokenRecord, error)
	ListTokens(ctx context.Context) ([]auth.TokenRecord, error)
	RevokeByID(ctx context.Context, id int64) error
}

func runAuthCLI(ctx context.Context, svc tokenCommandService, createName, role string, list bool, revokeID int64) error {
	if createName != "" {
		plain, rec, err := svc.CreateToken(ctx, createName, auth.Role(role))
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
		tokens, err := svc.ListTokens(ctx)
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
		return svc.RevokeByID(ctx, revokeID)
	}
	return fmt.Errorf("no auth command specified")
}
