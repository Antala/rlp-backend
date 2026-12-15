package admin

import (
	"fmt"
	"slices"
	"strings"
)

// Role is what an admin may see and do on the dashboard. An admin may hold several.
type Role string

const (
	RoleOperator       Role = "operator"
	RoleDataSteward    Role = "data-steward"
	RolePrivacyOfficer Role = "privacy-officer"
	RoleGuardian       Role = "guardian"
)

var roles = []Role{RoleOperator, RoleDataSteward, RolePrivacyOfficer, RoleGuardian}

// ParseRoles reads a comma-separated list of distinct roles, such as "operator,privacy-officer".
func ParseRoles(text string) ([]Role, error) {
	var parsed []Role
	for name := range strings.SplitSeq(text, ",") {
		role := Role(name)
		if !slices.Contains(roles, role) {
			return nil, fmt.Errorf("unknown role %q: roles are operator, data-steward, privacy-officer and guardian", name)
		}
		if slices.Contains(parsed, role) {
			return nil, fmt.Errorf("role %q given twice", name)
		}
		parsed = append(parsed, role)
	}
	return parsed, nil
}

// holdsAny reports whether an admin with these role names holds any of allowed.
func holdsAny(names []string, allowed []Role) bool {
	for _, name := range names {
		if slices.Contains(allowed, Role(name)) {
			return true
		}
	}
	return false
}

func roleNames(roles []Role) []string {
	names := make([]string, len(roles))
	for index, role := range roles {
		names[index] = string(role)
	}
	return names
}
