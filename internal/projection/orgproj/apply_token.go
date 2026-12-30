package orgproj

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// tokenFeature is bearer tokens. A token's row is with the accounts
// (accountTables), an installation token's narrowing and a revocation with the
// Apps (appAuthTables).
func tokenFeature() feature {
	return feature{
		Name: "tokens",
		Writes: map[eventlog.Type]projection.Write{
			orgdomain.TypeTokenIssued:  projection.Unchecked(applyTokenIssued),
			orgdomain.TypeTokenRevoked: projection.Unchecked(applyTokenRevoked),
		},
		Bumps: tokenBumpRules(),
	}
}

func tokenBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeTokenIssued:  none("a credential, not something GitHub shows"),
		orgdomain.TypeTokenRevoked: none("a credential, not something GitHub shows"),
	}
}

// applyTokenIssued records the token against its holder, a user or an App's
// bot. It bumps nothing: a token isn't part of anything an API serves.
func applyTokenIssued(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.TokenIssued) error {
	var scopes *string
	if p.Scopes != nil {
		sorted := slices.Sorted(slices.Values(p.Scopes))
		joined := strings.Join(sorted, ", ")
		scopes = &joined
	}
	if err := execOne(ctx, tx, `INSERT INTO tokens (token, actor_id, created_at, scopes, oauth_client_id)
		VALUES (?, (SELECT id FROM actors WHERE login_key = ? AND kind IN ('User', 'Bot')), ?, ?, ?)`,
		p.Token, key(p.Login), ts(ev), scopes, p.OAuthClientID); err != nil {
		return err
	}
	if p.Scopes != nil {
		return nil // a user's token
	}
	return applyInstallationToken(ctx, tx, ev.Seq, p)
}

// applyInstallationToken records a bot's token's grant: its installation
// (the bot's first if none was named), expiry and narrowing.
func applyInstallationToken(ctx context.Context, tx projection.Tx, seq int64, p orgdomain.TokenIssued) error {
	var inst any = p.Installation
	if p.Installation == 0 {
		var first sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT MIN(i.id) FROM installations i JOIN actors b ON b.id = i.app_id
			WHERE b.login_key = ?`, key(p.Login)).Scan(&first); err != nil {
			return fmt.Errorf("%w: %w", projection.ErrDatabase, err)
		}
		inst = first // NULL for a bot with no installation: such a token reaches nothing
	}
	var expires any
	if p.ExpiresAt != nil {
		expires = projection.FormatTime(*p.ExpiresAt)
	}
	if err := execOne(ctx, tx, `INSERT INTO installation_tokens (token, id, installation_id, expires_at, permissions_told, repos_told)
		VALUES (?, ?, ?, ?, ?, ?)`, p.Token, seq, inst, expires, p.Permissions != nil, p.Repositories != nil); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(p.Permissions)) {
		if err := exec(ctx, tx, `INSERT INTO installation_token_permissions (token, name, level) VALUES (?, ?, ?)`,
			p.Token, name, p.Permissions[name]); err != nil {
			return err
		}
	}
	for _, name := range p.Repositories {
		if err := exec(ctx, tx, `INSERT INTO installation_token_repos (token, repo_id)
			VALUES (?, (SELECT r.id FROM repos r WHERE r.full_name_key =
				(SELECT o.login_key FROM installations i JOIN actors o ON o.id = i.org_id WHERE i.id = ?) || '/' || ?))`,
			p.Token, p.Installation, key(name)); err != nil {
			return err
		}
	}
	return nil
}

// applyTokenRevoked marks the token revoked; it bumps nothing.
func applyTokenRevoked(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.TokenRevoked) error {
	return execOne(ctx, tx, `INSERT INTO revoked_tokens (token, revoked_at) VALUES (?, ?)`, p.Token, ts(ev))
}
