package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/hookproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

const msgNoService = "No notification service found" // believed, as the others are

// NotificationServicesListNotificationServices has a cursor, as the list of jobs has.
func (s *service) NotificationServicesListNotificationServices(ctx context.Context, _ oas.NotificationServicesListNotificationServicesParams) (*oas.NotificationServiceList, error) {
	x := exchangeFrom(ctx)
	window, err := x.window()
	if err != nil {
		return nil, err
	}
	got, err := s.Read.Hooks.Services(ctx, x.token.Organization.ID, window)
	switch {
	case errors.Is(err, projection.ErrCursor):
		return nil, x.fail(http.StatusBadRequest, "Invalid cursor")
	case err != nil:
		return nil, fmt.Errorf("list: %w", err)
	}
	items := make([]object, len(got.Items))
	for i, one := range got.Items {
		items[i] = x.notificationService(one)
	}
	return represent[oas.NotificationServiceList](object{"items": items, "links": x.links(window.Size, got.HasNext, got.EndCursor)})
}

// links are those of a list with a cursor. There is no next on its last page (believed;
// K19).
func (x *exchange) links(size int, more bool, end string) object {
	x.query.Set("per_page", strconv.Itoa(size))
	links := object{"self": x.address(x.query)}
	if more {
		x.query.Del("before")
		x.query.Set("after", end)
		links["next"] = x.address(x.query)
	}
	return links
}

func (s *service) NotificationServicesGetNotificationService(ctx context.Context, params oas.NotificationServicesGetNotificationServiceParams) (*oas.NotificationService, error) {
	return s.answerNotificationService(ctx, params.UUID)
}

func (s *service) notificationService(ctx context.Context, uuid string) (hookproj.Service, error) {
	x := exchangeFrom(ctx)
	got, err := s.Read.Hooks.Service(ctx, x.token.Organization.ID, uuid)
	return got, x.found(err, msgNoService)
}

func (s *service) answerNotificationService(ctx context.Context, uuid string) (*oas.NotificationService, error) {
	got, err := s.notificationService(ctx, uuid)
	if err != nil {
		return nil, err
	}
	return represent[oas.NotificationService](exchangeFrom(ctx).notificationService(got))
}

// notificationService is a webhook as the page's example of one has it. Its token is
// there in full, "so that callers can verify webhook tokens or HMAC signatures".
func (x *exchange) notificationService(s hookproj.Service) object {
	states := object{}
	for _, state := range hookdomain.BuildStates() {
		states[state] = s.BuildStates[state]
	}
	targets := []string{}
	switch s.Scope {
	case hookdomain.ScopeSomePipelines, hookdomain.ScopeExceptPipelines:
		targets = s.Targets.Pipelines
	case hookdomain.ScopeSomeClusters:
		targets = s.Targets.Clusters
	case hookdomain.ScopeAll, hookdomain.ScopeSomeTeams:
	}
	return object{
		"id": s.UUID, "graphql_id": ids.GraphQL(ids.WebhookService, s.UUID), "url": x.api + "/v2/organizations/" + x.token.Organization.Slug + "/services/" + s.UUID,
		"provider": object{"id": hookdomain.Provider, "name": "Webhook"}, "description": s.Description, "enabled": s.Enabled,
		"scope": string(s.Scope), "scope_uuids": targets, "branch_configuration": s.Branches, "build_states": states,
		"settings": object{
			"url": s.URL, "version": hookdomain.Version, "token": s.Token, "token_mode": string(s.TokenMode), "events": s.Events,
			"tls_verify": s.TLSVerify, "cluster_queue_ids": s.Targets.Queues,
		},
		"created_at": millis(s.CreatedAt), "created_by": user(s.CreatedBy),
	}
}

// serviceRequest is the body of a service's creation and of its update.
type serviceRequest struct {
	Provider    *string           `json:"provider"`
	Description *string           `json:"description"`
	Branches    *string           `json:"branch_configuration"`
	Scope       *hookdomain.Scope `json:"scope"`
	ScopeUUIDs  []string          `json:"scope_uuids"`
	BuildStates map[string]bool   `json:"build_states"`
	Settings    kept              `json:"settings"`
}

// serviceBody reads the request: a 422 is for "invalid, unavailable, unknown, or
// read-only fields", and so for one that no page has. A provider is looked at before its
// settings, which are others for another: "a service's provider cannot be changed".
func (x *exchange) serviceBody(creating bool) (in serviceRequest, err error) {
	if err := x.body(&in, reading{closed: true}); err != nil {
		return in, err
	}
	if !creating && in.Provider != nil && *in.Provider != hookdomain.Provider {
		return in, x.refuse([]fault{{Field: "provider", Words: "can't be changed"}})
	}
	if creating {
		if faults := faultsOf(hookdomain.CheckProvider(*in.Provider)); len(faults) > 0 {
			return in, x.refuse(faults)
		}
	}
	return in, nil
}

// options are what a request says, twice: as an event names pipelines, clusters and
// queues, and as the API does. scope is that which its UUIDs are of.
func (s *service) options(ctx context.Context, in serviceRequest, scope hookdomain.Scope, creating bool) (named, shown hookdomain.Options, faults []fault, err error) {
	named, queues, faults := in.Settings.webhook(creating)
	named.Description, named.Branches, named.Scope, named.BuildStates = in.Description, in.Branches, in.Scope, in.BuildStates
	shown = named
	organization := exchangeFrom(ctx).token.Organization.ID
	if queues != nil {
		named.Queues, shown.Queues = []hookdomain.QueueRef{}, []hookdomain.QueueRef{}
	}
	for _, uuid := range queues {
		cluster, key, err := s.Read.Pipelines.QueueNamed(ctx, organization, uuid)
		switch {
		case errors.Is(err, orgproj.ErrNotFound):
			faults = append(faults, fault{Field: "settings.cluster_queue_ids", Words: "must be of queues in the organization"})
		case err != nil:
			return named, shown, nil, fmt.Errorf("a service's queue: %w", err)
		}
		named.Queues, shown.Queues = append(named.Queues, hookdomain.QueueRef{Cluster: cluster, Queue: key}), append(shown.Queues, hookdomain.QueueRef{Queue: uuid})
	}
	if in.ScopeUUIDs == nil {
		return named, shown, faults, nil
	}
	list, listed := []string{}, append([]string{}, in.ScopeUUIDs...)
	for _, uuid := range in.ScopeUUIDs {
		name, err := s.target(ctx, organization, scope, uuid)
		switch {
		case errors.Is(err, orgproj.ErrNotFound):
			faults = append(faults, fault{Field: "scope_uuids", Words: "must be of the organization, and of what the scope is about"})
		case err != nil:
			return named, shown, nil, fmt.Errorf("a service's scope: %w", err)
		}
		list = append(list, name)
	}
	if scope == hookdomain.ScopeSomeClusters {
		named.Clusters, shown.Clusters = list, listed
	} else if len(listed) > 0 || scope != hookdomain.ScopeAll {
		named.Pipelines, shown.Pipelines = list, listed
	}
	return named, shown, faults, nil
}

// target is what an event calls a pipeline or a cluster that a scope is about.
func (s *service) target(ctx context.Context, organization int64, scope hookdomain.Scope, uuid string) (string, error) {
	if scope == hookdomain.ScopeSomeClusters {
		c, err := s.Read.Pipelines.Cluster(ctx, organization, uuid)
		return c.Name, err //nolint:wrapcheck // options wraps it
	}
	p, err := s.Read.Pipelines.PipelineByUUID(ctx, organization, uuid)
	return p.Slug, err //nolint:wrapcheck // as above
}

// webhook is the settings of a webhook, but for its queues, which are UUIDs.
func (k kept) webhook(creating bool) (o hookdomain.Options, queues []string, faults []fault) {
	var version *int
	for _, name := range slices.Sorted(maps.Keys(k)) {
		at := within("settings", name)
		into := map[string]struct {
			to   any
			kind string
		}{
			"url": {&o.URL, kindString}, "token": {&o.Token, kindString}, "token_mode": {&o.TokenMode, kindString}, "version": {&version, kindInteger},
			"events": {&o.Events, kindArray}, "tls_verify": {&o.TLSVerify, kindBoolean}, "cluster_queue_ids": {&queues, kindArray},
		}[name]
		switch {
		case into.to == nil:
			faults = append(faults, fault{Field: at, Words: wordsUnknown})
		case string(k[name]) == "null":
			faults = append(faults, fault{at, wordsNull, true})
		case json.Unmarshal(k[name], into.to) != nil:
			faults = append(faults, fault{Field: at, Words: wordsForKind(into.kind)})
		}
	}
	switch {
	case version == nil || *version == hookdomain.Version:
	case *version > hookdomain.Version || *version < 1:
		faults = append(faults, fault{Field: "settings.version", Words: wordsNotInTheList})
	case creating:
		faults = append(faults, fault{"settings.version", "no page has the payloads of a version before the latest", true})
	default: // "cannot be downgraded"
		faults = append(faults, fault{Field: "settings.version", Words: "can't be downgraded"})
	}
	return o, queues, faults
}

func (s *service) NotificationServicesCreateNotificationService(ctx context.Context, _ oas.NotificationServicesCreateNotificationServiceParams) (*oas.NotificationService, error) {
	x := exchangeFrom(ctx)
	in, err := x.serviceBody(true)
	if err != nil {
		return nil, err
	}
	scope := hookdomain.ScopeAll
	if in.Scope != nil {
		scope = *in.Scope
	}
	named, shown, faults, err := s.options(ctx, in, scope, true)
	if err != nil {
		return nil, err
	}
	all, err := s.Read.Hooks.Services(ctx, x.token.Organization.ID, projection.PageArgs{Size: 1})
	if err != nil {
		return nil, fmt.Errorf("how many there are: %w", err)
	}
	made := hookdomain.ServiceCreated{Organization: x.token.Organization.Slug, Provider: *in.Provider, Options: named}
	faults = append(faults, faultsOf(append(made.Refusals(all.Total), hookdomain.Made(shown).Refusals(nil)...))...)
	if len(faults) > 0 {
		return nil, x.refuse(faults)
	}
	ev, err := s.append(ctx, made)
	if err != nil {
		return nil, err
	}
	return s.answerNotificationService(ctx, ids.UUID(ev.At, ev.Seq, 0))
}

// NotificationServicesUpdateNotificationService changes "only the fields in the
// request". One that says what there is already records nothing.
func (s *service) NotificationServicesUpdateNotificationService(ctx context.Context, params oas.NotificationServicesUpdateNotificationServiceParams) (*oas.NotificationService, error) {
	x := exchangeFrom(ctx)
	got, err := s.notificationService(ctx, params.UUID)
	if err != nil {
		return nil, err
	}
	in, err := x.serviceBody(false)
	if err != nil {
		return nil, err
	}
	// As the API names what it is narrowed to, which is enough to say what is wrong.
	was := got.Service
	was.Pipelines, was.Clusters, was.Queues = got.Targets.Pipelines, got.Targets.Clusters, []hookdomain.QueueRef{}
	for _, uuid := range got.Targets.Queues {
		was.Queues = append(was.Queues, hookdomain.QueueRef{Queue: uuid})
	}
	scope := was.Scope
	if in.Scope != nil {
		scope = *in.Scope
	}
	named, shown, faults, err := s.options(ctx, in, scope, false)
	if err != nil {
		return nil, err
	}
	now := was.With(shown)
	if faults = append(faults, faultsOf(now.Refusals(&was))...); len(faults) > 0 {
		return nil, x.refuse(faults)
	}
	if !now.Rescoped(was) { // and may be about what isn't there any more
		named.Scope, named.Pipelines, named.Clusters = nil, nil, nil
	}
	if !reflect.DeepEqual(now, was) {
		ref := hookdomain.ServiceRef{Organization: x.token.Organization.Slug, Service: got.Number}
		if _, err := s.append(ctx, hookdomain.ServiceUpdated{ServiceRef: ref, Options: named}); err != nil {
			return nil, err
		}
	}
	return s.answerNotificationService(ctx, params.UUID)
}

func (s *service) NotificationServicesDeleteNotificationService(ctx context.Context, params oas.NotificationServicesDeleteNotificationServiceParams) error {
	got, err := s.notificationService(ctx, params.UUID)
	if err != nil {
		return err
	}
	_, err = s.append(ctx, hookdomain.ServiceDeleted{Organization: exchangeFrom(ctx).token.Organization.Slug, Service: got.Number})
	return err
}

// NotificationServicesEnableNotificationService turns a service on. One that is on
// already stays so (believed), and records nothing.
func (s *service) NotificationServicesEnableNotificationService(ctx context.Context, params oas.NotificationServicesEnableNotificationServiceParams) (*oas.NotificationService, error) {
	return s.turn(ctx, params.UUID, true)
}

func (s *service) NotificationServicesDisableNotificationService(ctx context.Context, params oas.NotificationServicesDisableNotificationServiceParams) (*oas.NotificationService, error) {
	return s.turn(ctx, params.UUID, false)
}

func (s *service) turn(ctx context.Context, uuid string, on bool) (*oas.NotificationService, error) {
	got, err := s.notificationService(ctx, uuid)
	if err != nil {
		return nil, err
	}
	ref := hookdomain.ServiceRef{Organization: exchangeFrom(ctx).token.Organization.Slug, Service: got.Number}
	switch {
	case on == got.Enabled:
	case on:
		_, err = s.append(ctx, hookdomain.ServiceEnabled{ServiceRef: ref})
	default:
		_, err = s.append(ctx, hookdomain.ServiceDisabled{ServiceRef: ref})
	}
	if err != nil {
		return nil, err
	}
	return s.answerNotificationService(ctx, uuid)
}
