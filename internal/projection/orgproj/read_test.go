package orgproj_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

func TestReadsNeedAClock(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	unbound, err := projection.New(orgproj.New(), consistproj.New())
	if err != nil {
		t.Fatal(err)
	}
	defer unbound.Close() //nolint:errcheck // a test
	if _, err := orgproj.NewReader(unbound).Repo(ctx, "alice", "acme/api"); !errors.Is(err, projection.ErrUnbound) {
		t.Errorf("an unbound reader: %v, want ErrUnbound", err)
	}
}

func TestViewerForToken(t *testing.T) {
	t.Parallel()

	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	w.do("bob", orgdomain.TokenIssued{Token: "bob-token", Login: "bob", Scopes: []string{"repo"}})
	w.do(orgdomain.HarnessActor, orgdomain.TokenIssued{Token: "builder-token", Login: "Builder[bot]"})

	for token, want := range map[string]orgproj.Viewer{"bob-token": "bob", "builder-token": "builder[bot]"} {
		got, err := rd.ViewerForToken(context.Background(), token)
		if err != nil || got != want {
			t.Errorf("token %q = %q, %v; want %q", token, got, err, want)
		}
	}
	for _, token := range []string{"nobody-token", "", "BOB-TOKEN"} {
		if _, err := rd.ViewerForToken(context.Background(), token); !errors.Is(err, orgproj.ErrNotFound) {
			t.Errorf("token %q: error = %v, want ErrNotFound", token, err)
		}
	}
}

// TestUserRepoSecurity: GitHub turns secret scanning and push protection on
// for every user's public repository (captured: ghtwin-admin/sandbox-a), not
// for a private one (believed: none is captured), so the twin derives them
// from the visibility as it is now.
func TestUserRepoSecurity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	rd := orgproj.NewReader(w.proj)
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "pub", Visibility: orgdomain.Public})
	w.do("dave", orgdomain.RepoCreated{Owner: "dave", Name: "priv", Visibility: orgdomain.Private})
	for _, c := range []struct {
		repo string
		want bool
	}{{"dave/pub", true}, {"dave/priv", false}} {
		r, err := rd.Repo(ctx, "dave", c.repo)
		if err != nil {
			t.Fatal(err)
		}
		if r.Security == nil || r.Security.SecretScanning != c.want || r.Security.SecretScanningPushProtection != c.want {
			t.Errorf("%s: security %+v, want secret scanning and push protection %t", c.repo, r.Security, c.want)
		}
	}
	w.do("dave", orgdomain.RepoVisibilityChanged{Repo: "dave/priv", Visibility: orgdomain.Public})
	if r, err := rd.Repo(ctx, "dave", "dave/priv"); err != nil || !r.Security.SecretScanning {
		t.Errorf("made public: %+v %v", r.Security, err)
	}
}
