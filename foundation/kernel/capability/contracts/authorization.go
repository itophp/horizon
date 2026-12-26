package contracts

import "slices"

// Authorization describes admission to a single capability version.
type Authorization string

const (
	AuthorizationAuthorized    Authorization = "authorized"
	AuthorizationAuthenticated Authorization = "authenticated"
	AuthorizationAnonymous     Authorization = "anonymous"
)

// AuthorizationMode works on module declarations before registration, too.
// A policy group or a dedicated anonymous origin already declares its audience.
// Parent-bound and system steps without grants have no public audience.
func (d Definition) AuthorizationMode() Authorization {
	switch {
	case d.Authorization != "":
		return d.Authorization
	case d.Permission != "":
		return AuthorizationAuthorized
	case d.AllowsAnonymous():
		return AuthorizationAnonymous
	}
	return ""
}

func (d Definition) authorizationProblems() []string {
	restricted := slices.Contains(d.Tags, "internal-only") || slices.Contains(d.Tags, "system-only")
	switch d.AuthorizationMode() {
	case AuthorizationAuthorized:
		if d.Permission == "" {
			return []string{"authorized requires a permission policy group"}
		}
	case AuthorizationAuthenticated:
		if d.Permission != "" || restricted || d.AllowsAnonymous() || d.MachineCallable {
			return []string{"authenticated requires a member capability without a permission group, anonymous origin, machine access or internal/system restriction"}
		}
	case AuthorizationAnonymous:
		if !d.AllowsAnonymous() {
			return []string{"anonymous requires a dedicated anonymous origin"}
		}
	case "":
		if !restricted {
			return []string{"missing authorization: declare a permission policy group, authenticated member access or an anonymous origin"}
		}
	default:
		return []string{"authorization must be authorized, authenticated or anonymous"}
	}
	return nil
}
