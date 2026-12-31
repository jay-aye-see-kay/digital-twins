package orgdomain

import (
	"slices"
	"strings"
)

// Scope is a classic OAuth scope a token can be granted
// (https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps).
// The list and the implications below are from GitHub's docs, believed: the
// captures only show the persona tokens' sets (docs/server.md).
type Scope string

// scopeTable is each scope and the scope that includes it, if any, one per
// line: a token with repo has public_repo, one with admin:org has write:org
// and read:org.
const scopeTable = `repo
repo:status repo
repo_deployment repo
public_repo repo
repo:invite repo
security_events repo
admin:repo_hook
write:repo_hook admin:repo_hook
read:repo_hook write:repo_hook
admin:org
write:org admin:org
read:org write:org
manage_runners:org admin:org
admin:public_key
write:public_key admin:public_key
read:public_key write:public_key
admin:org_hook
gist
notifications
user
read:user user
user:email user
user:follow user
project
read:project project
delete_repo
write:packages
read:packages write:packages
delete:packages
admin:gpg_key
write:gpg_key admin:gpg_key
read:gpg_key write:gpg_key
codespace
codespace:secrets codespace
workflow
admin:enterprise
manage_runners:enterprise admin:enterprise
manage_billing:enterprise admin:enterprise
read:enterprise admin:enterprise
scim:enterprise admin:enterprise
audit_log
read:audit_log audit_log
copilot
manage_billing:copilot copilot
write:network_configurations
read:network_configurations write:network_configurations
admin:ssh_signing_key
write:ssh_signing_key admin:ssh_signing_key
read:ssh_signing_key write:ssh_signing_key
write:discussion
read:discussion write:discussion
`

// parent is the scope that includes s ("" for none), and whether s is a
// scope at all.
func (s Scope) parent() (Scope, bool) {
	for line := range strings.Lines(scopeTable) {
		name, parent, _ := strings.Cut(strings.TrimSpace(line), " ")
		if Scope(name) == s {
			return Scope(parent), true
		}
	}
	return "", false
}

// Valid reports whether s is one of GitHub's classic OAuth scopes.
func (s Scope) Valid() bool {
	_, ok := s.parent()
	return ok
}

// Grants reports whether a token with the scopes given may do what needs s:
// it has s, or a scope that includes it.
func Grants(scopes []string, s Scope) bool {
	for c := s; c != ""; c, _ = c.parent() {
		if slices.Contains(scopes, string(c)) {
			return true
		}
	}
	return false
}
