package hookdomain

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// NotificationService is a notification service. What it is narrowed to is in Targets, and not by
// the names of Service.
type NotificationService struct {
	Service

	ID, Organization int64
	UUID             string
	Number           int
	CreatedAt        time.Time
	CreatedBy        orgdomain.User
	Targets          Targets
}

// Targets are the UUIDs of what a service is narrowed to, each in the order given.
type Targets struct{ Pipelines, Clusters, Queues []string }

// servicesWhere are the services for which some conditions hold, but for the deleted ones.
func servicesWhere(where []string, args ...any) statedb.Spec[NotificationService] {
	return statedb.Spec[NotificationService]{
		Select: `s.id, s.organization_id, s.uuid, s.number, s.description, s.url, s.token, s.token_mode, s.tls_verify, s.events, s.branch_configuration, s.scope, s.build_states, s.enabled, s.created_at,
			(SELECT json_group_array(p.uuid ORDER BY t.id) FROM notification_service_targets t JOIN pipelines p ON p.id = t.pipeline_id WHERE t.service_id = s.id),
			(SELECT json_group_array(c.uuid ORDER BY t.id) FROM notification_service_targets t JOIN clusters c ON c.id = t.cluster_id WHERE t.service_id = s.id),
			(SELECT json_group_array(q.uuid ORDER BY t.id) FROM notification_service_targets t JOIN queues q ON q.id = t.queue_id WHERE t.service_id = s.id), ` + orgdomain.UserColumns,
		From:  `FROM notification_services s JOIN users u ON u.id = s.created_by`,
		Where: append(where, `NOT s.deleted`), Args: args, ID: `s.id`,
		Scan: func(scan func(dest ...any) error) (s NotificationService, err error) {
			return s, scan(slices.Concat([]any{
				&s.ID, &s.Organization, &s.UUID, &s.Number, &s.Description, &s.URL, &s.Token, &s.TokenMode, &s.TLSVerify, statedb.ScanJSON(&s.Events), &s.Branches, &s.Scope,
				statedb.ScanJSON(&s.BuildStates), &s.Enabled, statedb.ScanTime(&s.CreatedAt),
				statedb.ScanJSON(&s.Targets.Pipelines), statedb.ScanJSON(&s.Targets.Clusters), statedb.ScanJSON(&s.Targets.Queues),
			}, s.CreatedBy.Columns())...)
		},
	}
}

const ofOrganization = `s.organization_id = ?`

// Services are an organisation's, "ordered from oldest to newest". The error is of a cursor.
func Services(db statedb.DB, organization int64, page statedb.PageArgs) (statedb.Paged[NotificationService], error) {
	s := servicesWhere([]string{ofOrganization}, organization)
	s.Page = page
	return statedb.Paginate(db.Context(), db, s)
}

// ServiceByUUID is an organisation's service with a UUID.
func ServiceByUUID(db statedb.DB, organization int64, uuid string) (NotificationService, bool) {
	return orgdomain.First(db, servicesWhere([]string{ofOrganization, `s.uuid = ?`}, organization, uuid))
}

// Any is whether any organisation has a service that is sent something.
func Any(db statedb.DB) bool {
	return db.Has(`SELECT 1 FROM notification_services WHERE enabled AND NOT deleted`)
}

// Enabled are the services of an organisation that are sent something, the oldest first.
func Enabled(db statedb.DB, organization int64) []NotificationService {
	return orgdomain.Page(db, servicesWhere([]string{ofOrganization, `s.enabled`}, organization), statedb.PageArgs{Size: MaxServices}).Items
}
