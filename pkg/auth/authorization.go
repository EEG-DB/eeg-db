package auth

import "fmt"

// Role defines API access level.
type Role string

const (
	RoleRead  Role = "read"
	RoleWrite Role = "write"
	RoleAdmin Role = "admin"
)

// Permission is a protocol-independent access requirement.
type Permission uint8

const (
	PermissionRead Permission = iota + 1
	PermissionWrite
	PermissionAdmin
)

// Allows reports whether role satisfies a protocol-independent permission.
func Allows(role Role, permission Permission) bool {
	if role == RoleAdmin {
		return true
	}
	switch permission {
	case PermissionRead:
		return role == RoleRead || role == RoleWrite
	case PermissionWrite:
		return role == RoleWrite
	case PermissionAdmin:
		return false
	default:
		return false
	}
}

func validateRole(role Role) error {
	switch role {
	case RoleRead, RoleWrite, RoleAdmin:
		return nil
	default:
		return fmt.Errorf("invalid role %q (want read|write|admin)", role)
	}
}
