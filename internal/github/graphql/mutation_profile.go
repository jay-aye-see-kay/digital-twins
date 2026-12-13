package graphql

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// The profile mutations (card 080): changeUserStatus, the viewer setting or
// clearing their status (resolver_status.go reads it). Believed, none
// recorded: the input's fields are the status as a whole (one left out is
// none), a status with no emoji, no message and full availability clears it
// (and takes no organisation or expiry), an organisation the viewer can't
// see is NOT_FOUND as node(id:) words it, and one they don't belong to is
// UNPROCESSABLE. A message of 81 characters is taken (captured,
// org-writes-graphql 040). An App's bot has no status (refused by
// the write gate, mutationWrites).

// ChangeUserStatus sets the viewer's status, in one UserStatusChanged, and
// answers it as they now see it (null once cleared).
func (m mutationResolver) ChangeUserStatus(ctx context.Context, input model.ChangeUserStatusInput) (*model.ChangeUserStatusPayload, error) {
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	p := orgdomain.UserStatusChanged{Login: string(v), Emoji: deref(input.Emoji), Message: deref(input.Message)}
	if input.LimitedAvailability != nil {
		p.LimitedAvailability = *input.LimitedAvailability
	}
	if !p.Clears() {
		if err := m.r.statusScope(ctx, input, &p); err != nil {
			return nil, err
		}
	}
	if err := m.r.command(ctx, "Mutation.changeUserStatus", p, refusals{
		notAllowed: func() error { return noPermission(v, "ChangeUserStatus") },
		invalid: func() error {
			return unprocessable("You can only limit your status to an organization you belong to.")
		},
	}); err != nil {
		return nil, err
	}
	out := &model.ChangeUserStatusPayload{ClientMutationID: input.ClientMutationID}
	s, ok, err := m.r.reader.Status(ctx, v, string(v))
	if err != nil {
		return nil, fmt.Errorf("twin: the status just written: %w", err)
	}
	if ok {
		out.Status = statusModel(s)
	}
	return out, nil
}

// statusOrg is the login of the organisation a status is limited to, by its
// node ID, or node(id:)'s NOT_FOUND.
func (r *Resolver) statusOrg(ctx context.Context, id string) (string, error) {
	kind, _, err := ids.ParseNode(id)
	if err != nil || kind != ids.Organization {
		return "", notFound("Could not resolve to a node with the global id of '%s'.", id)
	}
	return r.ownerOf(ctx, id)
}

// statusScope sets a status's expiry and organisation from the input (a
// cleared status has neither).
func (r *Resolver) statusScope(ctx context.Context, input model.ChangeUserStatusInput, p *orgdomain.UserStatusChanged) error {
	if input.ExpiresAt != nil {
		at, err := time.Parse(time.RFC3339, *input.ExpiresAt)
		if err != nil {
			return unprocessable("Expires at %q is not a date and time.", *input.ExpiresAt)
		}
		p.ExpiresAt = new(at.UTC().Truncate(time.Second))
	}
	if input.OrganizationID != nil {
		login, err := r.statusOrg(ctx, *input.OrganizationID)
		if err != nil {
			return err
		}
		p.Org = login
	}
	return nil
}
