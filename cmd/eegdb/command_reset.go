package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/EEG-DB/eeg-db/pkg/accountstore"
	"github.com/EEG-DB/eeg-db/pkg/audit"
	"github.com/EEG-DB/eeg-db/pkg/auth"
	"golang.org/x/term"
)

func resetOffline(ctx context.Context, dir string, cmd cliCommand, logger *audit.Logger) (err error) {
	store, err := accountstore.OpenOffline(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	users := store.UserRepository()
	user, _, err := users.LookupUser(ctx, strings.TrimSpace(cmd.username))
	if err != nil {
		return err
	}
	password, err := readResetPassword(cmd.passwordStdin)
	if err != nil {
		return err
	}
	service := auth.NewAccountService(users, true, 0)
	service.SetAuditLogger(logger)
	return service.ResetPassword(ctx, user.ID, password)
}

func readResetPassword(stdin bool) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		if !stdin {
			return "", fmt.Errorf("non-interactive reset requires --password-stdin")
		}
		password, err := readPasswordStdin(true, "")
		if strings.ContainsAny(password, "\r\n") {
			return "", fmt.Errorf("expected one password line")
		}
		return password, err
	}
	read := func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		value, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(value), err
	}
	fmt.Fprintln(os.Stderr, auth.PasswordRequirements)
	password, err := read("New password: ")
	if err != nil {
		return "", err
	}
	if err := auth.ValidatePassword(password); err != nil {
		return "", err
	}
	confirm, err := read("Confirm password: ")
	if err != nil {
		return "", err
	}
	if password != confirm {
		return "", fmt.Errorf("passwords do not match")
	}
	return password, nil
}
