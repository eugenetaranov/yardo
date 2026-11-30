package awsconf

import "regexp"

// adminRole: an ARN of a role (or root) that can do anything.
var adminRole = regexp.MustCompile(`(?i)(:root$|AdministratorAccess|/[^/]*admin[^/]*/)`)

// readOnlyRole: a role or permission set that only reads.
var readOnlyRole = regexp.MustCompile(`(?i)(ReadOnly|ViewOnly|SecurityAudit)`)

// IsAdmin: arn (a caller's ARN) is root or an admin role.
func IsAdmin(arn string) bool { return adminRole.MatchString(arn) }

// IsAdminRole: a role's name (an SSO permission set, a role_arn's name)
// is an admin one.
func IsAdminRole(role string) bool { return adminRole.MatchString("/" + role + "/") }

// IsReadOnlyRole: a role's name says it only reads.
func IsReadOnlyRole(role string) bool { return readOnlyRole.MatchString(role) }
