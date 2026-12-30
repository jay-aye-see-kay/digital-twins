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
			orgdomain.TypeTokenIssued:  projection.Checked(checkTokenIssued, applyTokenIssued),
			orgdomain.TypeTokenRevoked: projection.Checked(checkTokenRevoked, applyTokenRevoked),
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

func checkTokenIssued(db projection.DB, ev eventlog.Event, p orgdomain.TokenIssued) error {
	if err := orgdomain.ValidToken(p.Token); err != nil {
		return err
	}
	if _, err := WriterOf(db, ev); err != nil {
		return err
	}
	var bot bool
	if !db.Get(`SELECT kind = 'Bot' FROM actors WHERE login_key = ? AND kind <> 'Organization'`, []any{key(p.Login)}, &bot) {
		return fmt.Errorf("%w: token holder %q is not a user or an App's bot", eventlog.ErrReference, p.Login)
	}
	own := ev.Actor == orgdomain.HarnessActor || key(ev.Actor) == key(p.Login)
	var err error
	switch {
	case orgdomain.IsActions(p.Login):
		err = fmt.Errorf("%w: a token of %s is a job's (job_token_issued)", orgdomain.ErrBuiltinApp, p.Login)
	case orgdomain.IsMergeQueue(p.Login):
		err = fmt.Errorf("%w: no token acts as %s", orgdomain.ErrBuiltinApp, p.Login)
	case !own && bot:
		err = fmt.Errorf("%w: only the harness or the App issues a bot's token, not %q", eventlog.ErrNotAllowed, ev.Actor)
	case !own:
		err = fmt.Errorf("%w: %q can't issue a token for %q", eventlog.ErrNotAllowed, ev.Actor, p.Login)
	case bot:
		err = checkInstallationToken(db, ev, p)
	default:
		err = p.CheckOfUser()
	}
	if err != nil {
		return err
	}
	if err := p.CheckClientID(); err != nil {
		return err
	}
	// The harness may say anew what a token of the holder's is, or give one that is over.
	if ev.Actor == orgdomain.HarnessActor && db.Has(`SELECT 1 FROM tokens t JOIN actors a ON a.id = t.actor_id WHERE t.token = ?1
			AND (a.login_key = ?2 OR EXISTS (SELECT 1 FROM revoked_tokens r WHERE r.token = t.token))
			AND NOT EXISTS (SELECT 1 FROM installation_tokens i WHERE i.token = t.token AND i.job_id IS NOT NULL)`, p.Token, key(p.Login)) {
		return nil
	}
	return CheckTokenFree(db, p.Token)
}

func checkInstallationToken(db projection.DB, ev eventlog.Event, p orgdomain.TokenIssued) error {
	if err := p.CheckOfBot(ev); err != nil || p.Installation == 0 {
		return err
	}
	var slug, org string
	var suspended bool
	if !db.Get(`SELECT a.slug, o.login, i.suspended_at IS NOT NULL FROM installations i JOIN apps a ON a.id = i.app_id JOIN actors o ON o.id = i.org_id WHERE i.id = ?`,
		[]any{p.Installation}, &slug, &org, &suspended) {
		return fmt.Errorf("%w: installation %d", eventlog.ErrReference, p.Installation)
	}
	if key(slug+orgdomain.BotSuffix) != key(p.Login) {
		return fmt.Errorf("%w: installation %d is not %s's", eventlog.ErrNotAllowed, p.Installation, p.Login)
	}
	if suspended && ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: %w", orgdomain.ErrInstallationSuspended, eventlog.ErrNotAllowed)
	}
	if err := checkReposNamed(db, org, p.Repositories, p.Installation); err != nil {
		return err
	}
	if err := orgdomain.CheckLevels(p.Permissions); err != nil {
		return err
	}
	holds := heldLevels(db, `SELECT name, level FROM installation_permissions WHERE installation_id = ?`, p.Installation)
	if name, ok := orgdomain.Within(p.Permissions, holds); !ok {
		return fmt.Errorf("%w: the token's %s is more than the installation holds", eventlog.ErrNotAllowed, name)
	}
	return nil
}

func checkTokenRevoked(db projection.DB, ev eventlog.Event, p orgdomain.TokenRevoked) error {
	by, err := WriterOf(db, ev)
	if err != nil {
		return err
	}
	var holder int64
	var revoked bool
	switch {
	case !db.Get(`SELECT t.actor_id, EXISTS (SELECT 1 FROM revoked_tokens r WHERE r.token = t.token) FROM tokens t WHERE t.token = ?`, []any{p.Token}, &holder, &revoked):
		return fmt.Errorf("%w: token %q", eventlog.ErrReference, p.Token)
	case revoked:
		return fmt.Errorf("%w: token %q is already revoked", eventlog.ErrInvalid, p.Token)
	case ev.Actor != orgdomain.HarnessActor && (!by.Bot || by.ID != holder):
		return fmt.Errorf("%w: %q can't revoke that token", eventlog.ErrNotAllowed, ev.Actor)
	}
	return nil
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
	// One that is told anew is another by the same string.
	for _, table := range []string{"revoked_tokens", "installation_token_permissions", "installation_token_repos", "installation_tokens", "tokens"} {
		tx.ExecAll(`DELETE FROM `+table+` WHERE token = ?`, p.Token)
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

// applyTokenRevoked marks the token revoked, which ends a job's; it bumps nothing.
func applyTokenRevoked(ctx context.Context, tx projection.Tx, ev eventlog.Event, p orgdomain.TokenRevoked) error {
	tx.ExecAll(`UPDATE installation_tokens SET ended = 1 WHERE token = ? AND job_id IS NOT NULL`, p.Token)
	return execOne(ctx, tx, `INSERT INTO revoked_tokens (token, revoked_at) VALUES (?, ?)`, p.Token, ts(ev))
}
