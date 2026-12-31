package builddomain

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TypeJobUnblocked is the write type of JobUnblocked.
const TypeJobUnblocked write.Type = "job_unblocked"

// MaxMetaData is the most that a value of meta-data has: "a maximum of 100 kilobytes".
const MaxMetaData = 100 << 10

// JobUnblocked is a user opening a block or an input whose turn has come.
type JobUnblocked struct {
	JobRef

	// Fields are what was given for the step's fields, by their keys. Of a choice that
	// allows several, the values have a new line between them.
	Fields map[string]string `json:"fields,omitempty"`
	// Unblocker is the email address of the member who is shown as who did it, if that
	// isn't who asked.
	Unblocker string `json:"unblocker,omitempty"`
}

// WriteType implements write.Payload.
func (JobUnblocked) WriteType() write.Type { return TypeJobUnblocked }

// opening is a job to be unblocked, and the meta-data that its fields come to.
type opening struct {
	job      job
	metaData map[string]string
}

func checkJobUnblocked(db statedb.DB, w write.Write, p JobUnblocked) (o opening, err error) {
	if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return o, err
	}
	if p.Unblocker != "" {
		if err := orgdomain.RequireMember(db, p.Organization, p.Unblocker); err != nil {
			return o, err
		}
	}
	if o.job, err = p.find(db); err != nil {
		return o, err
	}
	if err := o.job.openable(w.At); err != nil {
		return o, err
	}
	filled, refusals := FillFields(o.job.fields(db), p.Fields)
	o.metaData = filled
	return o, refusal.Because(refusals...)
}

func applyJobUnblocked(tx statedb.Tx, w write.Write, p JobUnblocked, o opening) {
	j, b := o.job, o.job.build
	metaData, by := map[string]string{}, w.Actor
	if p.Unblocker != "" {
		by = p.Unblocker
	}
	tx.Get(`SELECT meta_data FROM builds WHERE id = ?`, []any{b.id}, statedb.ScanJSON(&metaData))
	maps.Copy(metaData, o.metaData) // "the build retains whichever value was written last"
	tx.Exec(`UPDATE builds SET meta_data = ?, unblocker_id = (SELECT id FROM users WHERE email_key = ?) WHERE id = ?`, encoded(metaData), orgdomain.Fold(by), b.id)
	tx.Exec(`UPDATE jobs SET unblocked_at = ?, unblocked_by = (SELECT id FROM users WHERE email_key = ?) WHERE id = ?`, statedb.FormatTime(w.At), orgdomain.Fold(by), j.id)
	derive(tx, w, b.id, cause{unblocked: true, jobs: []int64{j.id}})
}

// fields are those of a block or an input.
func (j job) fields(db statedb.DB) (out []steps.Field) {
	db.Get(`SELECT fields FROM jobs WHERE id = ?`, []any{j.id}, statedb.ScanJSON(&out))
	return out
}

// openable refuses a job that can't be unblocked at a time.
func (j job) openable(at time.Time) error {
	switch {
	case j.kind != steps.KindBlock && j.kind != steps.KindInput:
		return why(NotABlock, "This job type cannot be unblocked")
	case j.build.past(at):
		return why(UnblockPast, "This job can't be unblocked because the build has reached its maximum lifetime")
	case j.build.canceled:
		return why(UnblockCanceled, "Jobs from canceled builds cannot be unblocked")
	case j.state == jobs.Unblocked || j.state == jobs.UnblockedFailed:
		return why(UnblockedAlready, "This job has already been unblocked")
	case !j.unblockable: // "indicates whether it is able to be unblocked"
		return why(UnblockEarly, "This job can't be unblocked yet")
	}
	return nil
}

// FillFields is the meta-data that a block's fields come to with what was given for them,
// or why they can't be. A field that nothing was given for has its default (believed: it
// is what the form has filled in), and otherwise, if it isn't required, an empty text:
// "the metadata key will still be created".
func FillFields(fields []steps.Field, given map[string]string) (map[string]string, []refusal.Reason) {
	var all []refusal.Reason
	out := map[string]string{}
	for _, f := range fields {
		value, ok := given[f.Key]
		if !ok {
			value = strings.Join(f.Default, "\n")
		}
		if !f.Select { // "A text field normalizes line endings to Unix format"
			value = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(value)
		}
		if words, twins := refuseField(f, value); words != "" {
			all = append(all, refusal.Reason{Field: "fields." + f.Key, Words: words, Twin: twins})
		}
		out[f.Key] = value
	}
	for _, key := range slices.Sorted(maps.Keys(given)) {
		if _, known := out[key]; !known {
			all = append(all, refusal.Own("fields."+key, "the step has no such field, and no page says what becomes of it"))
		}
	}
	return out, all
}

// refuseField is why a value can't be a field's: words of the twin's, for what the pages
// have the form refuse (believed of the API), or for what the twin can't tell.
func refuseField(f steps.Field, value string) (words string, twins bool) {
	switch {
	case strings.TrimSpace(value) == "" && f.Required:
		return pipedomain.WordsBlank, false
	case len(value) > MaxMetaData:
		return fmt.Sprintf("is too long (maximum is %d bytes)", MaxMetaData), false
	case value == "":
		return "", false
	case f.Select:
		chosen := []string{value}
		if f.Multiple {
			chosen = strings.Split(value, "\n")
		}
		for _, v := range chosen {
			if !slices.ContainsFunc(f.Options, func(o steps.Option) bool { return o.Value == v }) {
				return "is not included in the list", false
			}
		}
	case f.Format != "": // "implicitly anchored to the beginning and end of the input"
		pattern, err := regexp.Compile(`^(?:` + f.Format + `)$`)
		if err != nil {
			return "its `format` is a regular expression that the twin can't read: " + err.Error(), true
		}
		if !pattern.MatchString(value) {
			return "is invalid", false
		}
	}
	return "", false
}
