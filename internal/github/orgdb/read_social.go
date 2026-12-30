package orgdb

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// ownerIs picks the owner `a` of a key or social account by login.
const ownerIs = `a.login_key = ?`

// Reads of follows, SSH keys and social accounts (card 068). Each is public:
// the same to every viewer, as GitHub shows a user's followers, keys and
// social accounts to anyone (GET /users/{username}/followers and the like;
// who may see the viewer's own lists is the API's rule).
//
// The lists are in the order things were added, by the write that added
// them: believed, as no capture lists a follower, a key or a social account.

// Followers lists the users who follow the user or organisation, in the
// order they followed. An unknown account is ErrNotFound.
func (r *Reader) Followers(ctx context.Context, login string, page statedb.PageArgs) (statedb.Paged[Account], error) {
	return r.follows(ctx, login, `f.target_id = `+accountByLogin, `a.id = f.follower_id`, page)
}

// Following lists the users the user follows, in the order they followed
// them. Organisations they follow aren't in it: GitHub's following lists are
// of users (GraphQL's FollowingConnection holds User; believed for REST's).
// An organisation follows no one, and an unknown account is ErrNotFound.
func (r *Reader) Following(ctx context.Context, login string, page statedb.PageArgs) (statedb.Paged[Account], error) {
	return r.follows(ctx, login, `f.follower_id = `+accountByLogin, `a.id = f.target_id AND a.kind = 'User'`, page)
}

func (r *Reader) follows(ctx context.Context, login, side, join string, page statedb.PageArgs) (statedb.Paged[Account], error) {
	if _, err := r.Owner(ctx, login); err != nil {
		return statedb.Paged[Account]{}, err
	}
	spec := statedb.Spec[Account]{
		Select: accountColumns, From: `FROM follows f JOIN actors a ON ` + join,
		Where: []string{side}, Args: []any{key(login)}, ID: "f.seq", Page: page,
		Scan: func(scan func(dest ...any) error) (Account, error) { return scanAccount(scan) },
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return statedb.Paged[Account]{}, fmt.Errorf("read follows: %w", err)
	}
	out, err := statedb.Paginate(ctx, db, spec)
	if err != nil {
		return statedb.Paged[Account]{}, fmt.Errorf("list follows: %w", err)
	}
	return out, nil
}

// Follows reports whether the user follower follows the user or
// organisation target. Either being unknown is a no.
func (r *Reader) Follows(ctx context.Context, follower, target string) (bool, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return false, fmt.Errorf("read follow: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COUNT(*) FROM follows WHERE follower_id = `+userByLogin+` AND target_id = `+accountByLogin, key(follower), key(target))
	if err != nil {
		return false, fmt.Errorf("read follow: %w", err)
	}
	return len(rows) == 1 && rows[0] > 0, nil
}

// FollowCounts are REST's followers and following of the account with the
// database ID: how many users follow it, and how many users it follows (the
// lengths of Followers and Following).
func (r *Reader) FollowCounts(ctx context.Context, id int64) (followers, following int, err error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("read follow counts: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) ([2]int, error) {
		var n [2]int
		return n, scanErr(rows.Scan(&n[0], &n[1]))
	}, `SELECT (SELECT COUNT(*) FROM follows WHERE target_id = ?),
		(SELECT COUNT(*) FROM follows f JOIN actors a ON a.id = f.target_id AND a.kind = 'User' WHERE f.follower_id = ?)`, id, id)
	if err != nil {
		return 0, 0, fmt.Errorf("read follow counts: %w", err)
	}
	return rows[0][0], rows[0][1], nil // one row: the SELECT has no FROM
}

// SSHKey is one of a user's SSH public keys.
type SSHKey struct {
	ID        int64
	Owner     Actor
	Use       orgdomain.SSHKeyUse
	Title     string
	Key       orgdomain.SSHKey
	ReadOnly  bool
	CreatedAt time.Time
}

const sshKeyColumns = `k.id, a.id, a.kind, a.login, ` + legacyAccount + `, k.use, k.title, k.key, k.read_only, k.created_at`

func scanSSHKey(scan func(dest ...any) error) (SSHKey, error) {
	var (
		k                SSHKey
		use, text, added string
		readOnly         int
	)
	if err := scan(&k.ID, &k.Owner.ID, &k.Owner.Kind, &k.Owner.Login, &k.Owner.Legacy, &use, &k.Title, &text, &readOnly, &added); err != nil {
		return SSHKey{}, scanErr(err)
	}
	k.Use, k.Key, k.ReadOnly = orgdomain.SSHKeyUse(use), orgdomain.SSHKey(text), readOnly != 0
	var err error
	if k.CreatedAt, err = statedb.ParseTime(added); err != nil {
		return SSHKey{}, fmt.Errorf("ssh key created_at: %w", err)
	}
	return k, nil
}

// SSHKeys lists the user's keys for the use, by ID: the order they were
// added. An unknown account is ErrNotFound; an organisation has none.
func (r *Reader) SSHKeys(ctx context.Context, login string, use orgdomain.SSHKeyUse, page statedb.PageArgs) (statedb.Paged[SSHKey], error) {
	if _, err := r.Owner(ctx, login); err != nil {
		return statedb.Paged[SSHKey]{}, err
	}
	spec := statedb.Spec[SSHKey]{
		Select: sshKeyColumns, From: `FROM ssh_keys k JOIN actors a ON a.id = k.user_id`,
		Where: []string{ownerIs, `k.use = ?`}, Args: []any{key(login), string(use)}, ID: "k.id", Page: page,
		Scan: scanSSHKey,
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return statedb.Paged[SSHKey]{}, fmt.Errorf("read ssh keys: %w", err)
	}
	out, err := statedb.Paginate(ctx, db, spec)
	if err != nil {
		return statedb.Paged[SSHKey]{}, fmt.Errorf("list ssh keys: %w", err)
	}
	return out, nil
}

// SSHKeyByID is the key with the database ID, for the use, or ErrNotFound.
func (r *Reader) SSHKeyByID(ctx context.Context, id int64, use orgdomain.SSHKeyUse) (SSHKey, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return SSHKey{}, fmt.Errorf("read ssh key: %w", err)
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (SSHKey, error) { return scanSSHKey(rows.Scan) },
		`SELECT `+sshKeyColumns+` FROM ssh_keys k JOIN actors a ON a.id = k.user_id WHERE k.id = ? AND k.use = ?`, id, string(use))
	if err != nil {
		return SSHKey{}, fmt.Errorf("read ssh key: %w", err)
	}
	if len(rows) == 0 {
		return SSHKey{}, fmt.Errorf("%w: %s key %d", ErrNotFound, use, id)
	}
	return rows[0], nil
}

// SocialAccount is one of a user's social accounts, with its provider
// derived from the URL.
type SocialAccount struct {
	URL      string
	Provider orgdomain.SocialProvider
}

// SocialAccounts lists the user's social accounts in the order they were
// added, as GraphQL's socialAccounts says ("ordered as they appear on the
// user's profile"). An unknown account is ErrNotFound; an organisation has
// none.
func (r *Reader) SocialAccounts(ctx context.Context, login string, page statedb.PageArgs) (statedb.Paged[SocialAccount], error) {
	if _, err := r.Owner(ctx, login); err != nil {
		return statedb.Paged[SocialAccount]{}, err
	}
	spec := statedb.Spec[SocialAccount]{
		Select: `s.url`, From: `FROM social_accounts s JOIN actors a ON a.id = s.user_id`,
		Where: []string{ownerIs}, Args: []any{key(login)}, ID: "s.ord", Page: page,
		Scan: func(scan func(dest ...any) error) (SocialAccount, error) {
			var s SocialAccount
			if err := scan(&s.URL); err != nil {
				return SocialAccount{}, scanErr(err)
			}
			s.Provider = orgdomain.SocialProviderOf(s.URL)
			return s, nil
		},
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return statedb.Paged[SocialAccount]{}, fmt.Errorf("read social accounts: %w", err)
	}
	out, err := statedb.Paginate(ctx, db, spec)
	if err != nil {
		return statedb.Paged[SocialAccount]{}, fmt.Errorf("list social accounts: %w", err)
	}
	return out, nil
}
