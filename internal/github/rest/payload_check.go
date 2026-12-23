package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payloads of check runs and check suites.

func (s *service) aboutCheck(ctx context.Context, x *exchange, p webhook.Payload) (webhook.AboutCheck, orgproj.Repo, error) {
	about, ok := p.About.(webhook.AboutCheck)
	if !ok {
		return about, orgproj.Repo{}, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return about, r, fmt.Errorf("payload repository: %w", err)
	}
	return about, r, nil
}

// payloadSuite is a check suite as REST has it, without its repository, which
// a webhook's payload has beside it.
func (s *service) payloadSuite(ctx context.Context, x *exchange, r orgproj.Repo, id int64) (*obj, error) {
	suite, err := s.pulls.CheckSuite(ctx, x.viewer, r.ID, id)
	if err != nil {
		return nil, fmt.Errorf("payload check suite: %w", err)
	}
	c, err := s.pulls.Commit(ctx, x.viewer, r.ID, suite.HeadSHA)
	if err != nil {
		return nil, fmt.Errorf("payload check suite: %w", err)
	}
	o, err := s.checkSuiteObj(ctx, x, x.viewer, r, c, suite)
	if err != nil {
		return nil, err
	}
	o.without("repository")
	return o, nil
}

// checkRunPayload is a run as REST has it, but for its suite, of which REST has
// only the ID, and an external_id its App didn't give: an empty string here, as
// the schema and every published sample have it (docs/webhooks.md, open question
// W37).
func checkRunPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, r, err := s.aboutCheck(ctx, x, p)
	if err != nil {
		return nil, err
	}
	run, err := s.pulls.CheckRun(ctx, x.viewer, r.ID, about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload check run: %w", err)
	}
	o, err := s.checkRunObj(ctx, x, x.viewer, r, run)
	if err != nil {
		return nil, err
	}
	if run.ExternalID == nil {
		o.set("external_id", "")
	}
	suite, err := s.payloadSuite(ctx, x, r, run.SuiteID)
	if err != nil {
		return nil, err
	}
	suite.without("head_commit", "latest_check_runs_count", "check_runs_url")
	return newObj().set("check_run", o.set("check_suite", suite)).
		setIf(p.Action == "requested_action", "requested_action", newObj().set("identifier", about.Identifier)), nil
}

func checkSuitePayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, r, err := s.aboutCheck(ctx, x, p)
	if err != nil {
		return nil, err
	}
	suite, err := s.payloadSuite(ctx, x, r, about.ID)
	if err != nil {
		return nil, err
	}
	return newObj().set("check_suite", suite), nil
}
