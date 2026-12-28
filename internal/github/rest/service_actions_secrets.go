package rest

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/sealedbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Secrets of GitHub Actions (card 381, docs/actions-config.md#secrets): a repository's and
// an organisation's, over REST in both versions. No answer has a secret's value. GraphQL
// has none of it.

const (
	// msgSecretName and msgSecretPrefix are the 422s for a name that the naming conventions
	// don't allow (documented, the conventions; the status is believed and the words
	// remembered).
	msgSecretName   = "Secret names can only contain alphanumeric characters ([a-z], [A-Z], [0-9]) or underscores (_). Spaces are not allowed. Must start with a letter ([a-z], [A-Z]) or underscores (_)."
	msgSecretPrefix = "Secret names must not start with GITHUB_."
	// msgSecretKey is the 422 for a key_id that isn't the key's (believed, V11: the status,
	// and the words are the twin's).
	msgSecretKey = "key_id is not the ID of the public key" //nolint:gosec // an answer's words, and no credential
	// base64Pattern is the description's pattern of encrypted_value, as GitHub's 422 for
	// a body that fails its schema names it (believed).
	base64Pattern = "/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=|[A-Za-z0-9+/]{4})$/"
)

// secretsKey is the key that the secrets of a repository or of an organisation are sealed
// for: a Curve25519 key of the twin's seed and of whose it is, so the same for as long as
// the twin has its seed, and another under another seed. It is no event: what the log
// keeps of a secret is its value, which doesn't hang on the key.
func (s *service) secretsKey(whose string, id int64) (sealedbox.Key, error) {
	key, err := sealedbox.FromSeed(s.random.Seed("actions secrets key of " + whose + " " + strconv.FormatInt(id, 10)))
	if err != nil {
		return key, fmt.Errorf("secrets key: %w", err)
	}
	return key, nil
}

func publicKey(key sealedbox.Key) *oas.ActionsPublicKey {
	return &oas.ActionsPublicKey{KeyID: key.ID(), Key: key.Public()}
}

// opened is the secret that a body has: sealed says that it wasn't sealed for the key,
// which GitHub takes all the same, as it opens nothing until a job reads it (believed,
// V10). A key_id that isn't the key's is refused, and so is what isn't base64 (the
// description's pattern) and a secret that is empty (V12).
func (x *exchange) opened(key sealedbox.Key, keyID, encrypted string) (value string, sealed bool, err error) {
	if keyID != key.ID() {
		return "", false, x.fail(http.StatusUnprocessableEntity, msgSecretKey)
	}
	box, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return "", false, x.fail(http.StatusUnprocessableEntity, invalidRequest+fmt.Sprintf("%q does not match %s.", encrypted, base64Pattern))
	}
	secret, ok := key.Open(box)
	switch {
	case !ok:
		return "", true, nil
	case len(secret) == 0:
		return "", false, x.notImplemented("GitHub's answer to a secret that is empty")
	}
	return string(secret), false, nil
}

func (x *exchange) secretRefusals(forbidden func() error) refusals {
	return x.actionsRefusals("secret", forbidden, nil)
}

func secretObj(e orgproj.ActionsEntry) *obj {
	return newObj().set("name", e.Name).set("created_at", timestamp(e.CreatedAt)).set("updated_at", timestamp(e.UpdatedAt))
}

// orgSecretObj is an organisation's: as orgVariableObj.
func (x *exchange) orgSecretObj(o orgproj.Org, e orgproj.ActionsEntry) *obj {
	return secretObj(e).set("visibility", e.Visibility).
		setIf(e.Visibility == orgdomain.ActionsVisibilitySelected, "selected_repositories_url", x.orgAPI(o.Actor)+"/actions/secrets/"+e.Name+"/repositories")
}

// ActionsGetRepoPublicKey is GET /repos/{owner}/{repo}/actions/secrets/public-key, for
// "anyone with read access to the repository" (documented), with repo for a private one.
// Nobody gets the 401 (believed).
func (s *service) ActionsGetRepoPublicKey(ctx context.Context, p oas.ActionsGetRepoPublicKeyParams) (*oas.ActionsPublicKey, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if g := x.cred.Installation; g != nil {
		if err := s.covers(ctx, x, r, g); err != nil {
			return nil, err
		}
	} else if err := x.requireAuth(v, x.op.docs); err != nil {
		return nil, err
	}
	key, err := s.secretsKey("repository", r.ID)
	if err != nil {
		return nil, err
	}
	return publicKey(key), nil
}

// ActionsListRepoSecrets is GET /repos/{owner}/{repo}/actions/secrets.
func (s *service) ActionsListRepoSecrets(ctx context.Context, p oas.ActionsListRepoSecretsParams) (*oas.ActionsListRepoSecretsOKHeaders, error) {
	x := exchangeFrom(ctx)
	r, err := s.actionsRepo(ctx, x, p.Owner, p.Repo, x.scoped(scopeRepo))
	if err != nil {
		return nil, err
	}
	all, err := s.reader.RepoActionsValues(ctx, orgproj.ActionsSecrets, r.ID)
	if err != nil {
		return nil, fmt.Errorf("secrets: %w", err)
	}
	list, link, err := repoSecrets(x, all, p.PerPage, p.Page, fmt.Sprintf("/repositories/%d/actions/secrets", r.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListRepoSecretsOKHeaders{Link: link, Response: oas.ActionsListRepoSecretsOK{TotalCount: len(all), Secrets: list}}, nil
}

// repoSecrets is a page of secrets as a repository's, 30 to a page and 100 at most
// (documented: these lists have the common parameter, unlike the variables').
func repoSecrets(x *exchange, all []orgproj.ActionsEntry, perPage, pageNo oas.OptString, path string) ([]oas.ActionsSecret, oas.OptString, error) {
	return actionsList[oas.ActionsSecret](x, all, perPage, pageNo, defaultPerPage, maxPerPage, path, secretObj)
}

// ActionsListRepoOrganizationSecrets is GET
// /repos/{owner}/{repo}/actions/organization-secrets: "all organization secrets shared
// with a repository".
func (s *service) ActionsListRepoOrganizationSecrets(ctx context.Context, p oas.ActionsListRepoOrganizationSecretsParams) (*oas.ActionsListRepoOrganizationSecretsOKHeaders, error) {
	x := exchangeFrom(ctx)
	r, err := s.actionsRepo(ctx, x, p.Owner, p.Repo, x.scoped(scopeRepo))
	if err != nil {
		return nil, err
	}
	all, err := s.reader.OrgActionsValuesFor(ctx, orgproj.ActionsSecrets, r.ID)
	if err != nil {
		return nil, fmt.Errorf("secrets: %w", err)
	}
	list, link, err := repoSecrets(x, all, p.PerPage, p.Page, fmt.Sprintf("/repositories/%d/actions/organization-secrets", r.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListRepoOrganizationSecretsOKHeaders{Link: link, Response: oas.ActionsListRepoOrganizationSecretsOK{TotalCount: len(all), Secrets: list}}, nil
}

func (s *service) repoSecret(ctx context.Context, x *exchange, r orgproj.Repo, name string) (orgproj.ActionsEntry, error) {
	e, err := s.reader.RepoActionsValue(ctx, orgproj.ActionsSecrets, r.ID, name)
	return actionsValueOf(x, e, err)
}

// ActionsGetRepoSecret is GET /repos/{owner}/{repo}/actions/secrets/{secret_name}.
func (s *service) ActionsGetRepoSecret(ctx context.Context, p oas.ActionsGetRepoSecretParams) (*oas.ActionsSecret, error) {
	x := exchangeFrom(ctx)
	r, err := s.actionsRepo(ctx, x, p.Owner, p.Repo, x.scoped(scopeRepo))
	if err != nil {
		return nil, err
	}
	e, err := s.repoSecret(ctx, x, r, p.SecretName)
	if err != nil {
		return nil, err
	}
	return represented[oas.ActionsSecret](secretObj(e), nil)
}

// ActionsCreateOrUpdateRepoSecret is PUT of the same: 201 for a new one, 204 for one that
// was there.
func (s *service) ActionsCreateOrUpdateRepoSecret(ctx context.Context, req *oas.ActionsCreateOrUpdateRepoSecretReq, p oas.ActionsCreateOrUpdateRepoSecretParams) (oas.ActionsCreateOrUpdateRepoSecretRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesActionsRepo(ctx, x, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if err := x.actionsName(p.SecretName, msgSecretName, msgSecretPrefix); err != nil {
		return nil, err
	}
	key, err := s.secretsKey("repository", r.ID)
	if err != nil {
		return nil, err
	}
	set := orgdomain.ActionsSecretSet{Repo: r.FullName(), Name: p.SecretName}
	if set.Value, set.Sealed, err = x.opened(key, req.KeyID, req.EncryptedValue); err != nil {
		return nil, err
	}
	was, err := s.reader.RepoActionsValue(ctx, orgproj.ActionsSecrets, r.ID, p.SecretName)
	if err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("secret: %w", err)
	}
	if err := s.command(x, v, set, x.secretRefusals(x.needRepoAdmin)); err != nil {
		return nil, err
	}
	if was.ID != 0 {
		return &oas.ActionsCreateOrUpdateRepoSecretNoContent{}, nil
	}
	return &oas.EmptyObject{}, nil
}

// ActionsDeleteRepoSecret is DELETE of the same: 204, or 404 for one that isn't there
// (believed).
func (s *service) ActionsDeleteRepoSecret(ctx context.Context, p oas.ActionsDeleteRepoSecretParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesActionsRepo(ctx, x, p.Owner, p.Repo)
	if err != nil {
		return err
	}
	e, err := s.repoSecret(ctx, x, r, p.SecretName)
	if err != nil {
		return err
	}
	return s.command(x, v, orgdomain.ActionsSecretDeleted{Repo: r.FullName(), Name: e.Name}, x.secretRefusals(x.needRepoAdmin))
}

// ActionsGetOrgPublicKey is GET /orgs/{org}/actions/secrets/public-key.
func (s *service) ActionsGetOrgPublicKey(ctx context.Context, p oas.ActionsGetOrgPublicKeyParams) (*oas.ActionsPublicKey, error) {
	x := exchangeFrom(ctx)
	o, err := s.actionsOrg(ctx, x, p.Org)
	if err != nil {
		return nil, err
	}
	key, err := s.secretsKey("organization", o.ID)
	if err != nil {
		return nil, err
	}
	return publicKey(key), nil
}

// ActionsListOrgSecrets is GET /orgs/{org}/actions/secrets.
func (s *service) ActionsListOrgSecrets(ctx context.Context, p oas.ActionsListOrgSecretsParams) (*oas.ActionsListOrgSecretsOKHeaders, error) {
	list, total, link, err := orgActionsList[oas.OrganizationActionsSecret](ctx, s, p.Org, orgproj.ActionsSecrets, p.PerPage, p.Page, defaultPerPage, maxPerPage, (*exchange).orgSecretObj)
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListOrgSecretsOKHeaders{Link: link, Response: oas.ActionsListOrgSecretsOK{TotalCount: total, Secrets: list}}, nil
}

func (s *service) orgSecret(ctx context.Context, x *exchange, o orgproj.Org, name string) (orgproj.ActionsEntry, error) {
	e, err := s.reader.OrgActionsValue(ctx, orgproj.ActionsSecrets, o.ID, name)
	return actionsValueOf(x, e, err)
}

// readsOrgSecret is an owner's read of one of them.
func (s *service) readsOrgSecret(ctx context.Context, x *exchange, org, name string) (orgproj.Org, orgproj.ActionsEntry, error) {
	o, err := s.actionsOrg(ctx, x, org)
	if err != nil {
		return o, orgproj.ActionsEntry{}, err
	}
	e, err := s.orgSecret(ctx, x, o, name)
	return o, e, err
}

// writesOrgSecret is an owner's write of one of them.
func (s *service) writesOrgSecret(ctx context.Context, x *exchange, org, name string) (orgproj.Org, orgproj.ActionsEntry, error) {
	o, err := s.writesActionsOrg(ctx, x, org)
	if err != nil {
		return o, orgproj.ActionsEntry{}, err
	}
	e, err := s.orgSecret(ctx, x, o, name)
	return o, e, err
}

// ActionsGetOrgSecret is GET /orgs/{org}/actions/secrets/{secret_name}.
func (s *service) ActionsGetOrgSecret(ctx context.Context, p oas.ActionsGetOrgSecretParams) (*oas.OrganizationActionsSecret, error) {
	x := exchangeFrom(ctx)
	o, e, err := s.readsOrgSecret(ctx, x, p.Org, p.SecretName)
	if err != nil {
		return nil, err
	}
	return represented[oas.OrganizationActionsSecret](x.orgSecretObj(o, e), nil)
}

// ActionsCreateOrUpdateOrgSecret is PUT of the same: 201 for a new one, 204 for one that
// was there. One whose visibility is "selected" and that names no repositories keeps
// those it has (believed, V13).
func (s *service) ActionsCreateOrUpdateOrgSecret(ctx context.Context, req *oas.ActionsCreateOrUpdateOrgSecretReq, p oas.ActionsCreateOrUpdateOrgSecretParams) (oas.ActionsCreateOrUpdateOrgSecretRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.writesActionsOrg(ctx, x, p.Org)
	if err != nil {
		return nil, err
	}
	if err := x.actionsName(p.SecretName, msgSecretName, msgSecretPrefix); err != nil {
		return nil, err
	}
	key, err := s.secretsKey("organization", o.ID)
	if err != nil {
		return nil, err
	}
	set := orgdomain.ActionsSecretSet{Org: o.Login, Name: p.SecretName, Visibility: string(req.Visibility)}
	if set.Value, set.Sealed, err = x.opened(key, req.KeyID, req.EncryptedValue); err != nil {
		return nil, err
	}
	if set.SelectedRepositories, err = s.selectedRepoNames(ctx, x, o, req.SelectedRepositoryIds); err != nil {
		return nil, err
	}
	was, err := s.reader.OrgActionsValue(ctx, orgproj.ActionsSecrets, o.ID, p.SecretName)
	if err != nil && !isNotFound(err) {
		return nil, fmt.Errorf("secret: %w", err)
	}
	if err := s.command(x, v, set, x.secretRefusals(x.notFound)); err != nil {
		return nil, err
	}
	if was.ID != 0 {
		return &oas.ActionsCreateOrUpdateOrgSecretNoContent{}, nil
	}
	return &oas.EmptyObject{}, nil
}

// ActionsDeleteOrgSecret is DELETE of the same: 204.
func (s *service) ActionsDeleteOrgSecret(ctx context.Context, p oas.ActionsDeleteOrgSecretParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, err := s.writesOrgSecret(ctx, x, p.Org, p.SecretName)
	if err != nil {
		return err
	}
	return s.command(x, v, orgdomain.ActionsSecretDeleted{Org: o.Login, Name: e.Name}, x.secretRefusals(x.notFound))
}

// ActionsListSelectedReposForOrgSecret is GET
// /orgs/{org}/actions/secrets/{secret_name}/repositories. The description has no 409
// for one whose visibility isn't "selected", as it has for a variable's and for this
// secret's two operations on one repository: it is answered all the same (believed, V14).
func (s *service) ActionsListSelectedReposForOrgSecret(ctx context.Context, p oas.ActionsListSelectedReposForOrgSecretParams) (*oas.ActionsListSelectedReposForOrgSecretOK, error) {
	x := exchangeFrom(ctx)
	o, e, err := s.readsOrgSecret(ctx, x, p.Org, p.SecretName)
	if err != nil {
		return nil, err
	}
	all, err := s.actionsSelected(ctx, x, e)
	if err != nil {
		return nil, err
	}
	page, link, err := actionsPage(x, all, p.PerPage, p.Page, defaultPerPage, maxPerPage, fmt.Sprintf("/organizations/%d/actions/secrets/%s/repositories", o.ID, e.Name))
	if err != nil {
		return nil, err
	}
	x.pageLink = link.Value
	list, err := s.minimalRepos(ctx, x, auth.ViewerFrom(ctx), page)
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListSelectedReposForOrgSecretOK{TotalCount: len(all), Repositories: list}, nil
}

// ActionsSetSelectedReposForOrgSecret is PUT of the same: 204, and 409 as above.
func (s *service) ActionsSetSelectedReposForOrgSecret(ctx context.Context, req *oas.ActionsSetSelectedReposForOrgSecretReq, p oas.ActionsSetSelectedReposForOrgSecretParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, err := s.writesOrgSecret(ctx, x, p.Org, p.SecretName)
	if err != nil {
		return err
	}
	if e.Visibility != orgdomain.ActionsVisibilitySelected {
		return x.fail(http.StatusConflict, msgActionsNotSelected)
	}
	ids := req.SelectedRepositoryIds
	if ids == nil {
		ids = []int{}
	}
	names, err := s.selectedRepoNames(ctx, x, o, ids)
	if err != nil {
		return err
	}
	if same, err := s.selectsThose(ctx, e, ids); err != nil || same {
		return err
	}
	return s.command(x, v, orgdomain.ActionsSecretRepositoriesSet{Org: o.Login, Name: e.Name, Repositories: names}, x.secretRefusals(x.notFound))
}

// ActionsAddSelectedRepoToOrgSecret is PUT
// /orgs/{org}/actions/secrets/{secret_name}/repositories/{repository_id}: 204, and 409
// for a secret whose visibility isn't "selected".
func (s *service) ActionsAddSelectedRepoToOrgSecret(ctx context.Context, p oas.ActionsAddSelectedRepoToOrgSecretParams) (oas.ActionsAddSelectedRepoToOrgSecretRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, r, has, err := s.selects(ctx, x, p.Org, p.SecretName, p.RepositoryID, s.writesOrgSecret)
	if err != nil {
		return nil, err
	}
	if !has {
		if err := s.command(x, v, orgdomain.ActionsSecretRepositoryAdded{Org: o.Login, Name: e.Name, Repo: r.FullName()}, x.secretRefusals(x.notFound)); err != nil {
			return nil, err
		}
	}
	return &oas.ActionsAddSelectedRepoToOrgSecretNoContent{}, nil
}

// ActionsRemoveSelectedRepoFromOrgSecret is DELETE of the same.
func (s *service) ActionsRemoveSelectedRepoFromOrgSecret(ctx context.Context, p oas.ActionsRemoveSelectedRepoFromOrgSecretParams) (oas.ActionsRemoveSelectedRepoFromOrgSecretRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, r, has, err := s.selects(ctx, x, p.Org, p.SecretName, p.RepositoryID, s.writesOrgSecret)
	if err != nil {
		return nil, err
	}
	if has {
		if err := s.command(x, v, orgdomain.ActionsSecretRepositoryRemoved{Org: o.Login, Name: e.Name, Repo: r.FullName()}, x.secretRefusals(x.notFound)); err != nil {
			return nil, err
		}
	}
	return &oas.ActionsRemoveSelectedRepoFromOrgSecretNoContent{}, nil
}

func isNotFound(err error) bool { return errors.Is(err, orgproj.ErrNotFound) }
