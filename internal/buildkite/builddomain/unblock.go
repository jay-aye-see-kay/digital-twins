package builddomain

import (
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TypeJobUnblocked is the event type of JobUnblocked.
const TypeJobUnblocked eventlog.Type = "job_unblocked"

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

// EventType implements eventlog.Payload.
func (JobUnblocked) EventType() eventlog.Type { return TypeJobUnblocked }

func (p JobUnblocked) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	if p.Unblocker != "" {
		if err := d.org.RequireMember(p.Organization, p.Unblocker); err != nil {
			return err //nolint:wrapcheck // as above
		}
	}
	b, j, err := d.job(p.JobRef)
	if err != nil {
		return err
	}
	if err := b.facts(j, ev.At).UnblockRefusal().err(); err != nil {
		return err
	}
	_, refusals := FillFields(j.step.Block.Fields, p.Fields)
	return pipedomain.Refused(refusals) //nolint:wrapcheck // as above
}

func (p JobUnblocked) apply(d *Domain, _ eventlog.Event) {
	d.report(p.JobRef, func(_ *build, j *job) { j.report.Unblocked = true })
}

// UnblockRefusal is why a job can't be unblocked, or nil.
func (f JobFacts) UnblockRefusal() *JobRefusal {
	switch {
	case f.Kind != steps.KindBlock && f.Kind != steps.KindInput:
		return &JobRefusal{http.StatusBadRequest, "This job type cannot be unblocked"}
	case f.Past:
		return &JobRefusal{http.StatusBadRequest, "This job can't be unblocked because the build has reached its maximum lifetime"}
	case f.BuildCanceled:
		return &JobRefusal{http.StatusUnprocessableEntity, "Jobs from canceled builds cannot be unblocked"}
	case f.State == jobs.Unblocked || f.State == jobs.UnblockedFailed:
		return &JobRefusal{http.StatusUnprocessableEntity, "This job has already been unblocked"}
	case !f.Unblockable: // "indicates whether it is able to be unblocked"
		return &JobRefusal{http.StatusUnprocessableEntity, "This job can't be unblocked yet"}
	}
	return nil
}

// FillFields is the meta-data that a block's fields come to with what was given for them,
// or why they can't be. A field that nothing was given for has its default (believed: it
// is what the form has filled in), and otherwise, if it isn't required, an empty text:
// "the metadata key will still be created".
func FillFields(fields []steps.Field, given map[string]string) (map[string]string, []pipedomain.Refusal) {
	var all []pipedomain.Refusal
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
			all = append(all, pipedomain.Refusal{Field: "fields." + f.Key, Words: words, Twin: twins})
		}
		out[f.Key] = value
	}
	for _, key := range slices.Sorted(maps.Keys(given)) {
		if _, known := out[key]; !known {
			all = append(all, pipedomain.Refusal{Field: "fields." + key, Words: "the step has no such field, and no page says what becomes of it", Twin: true})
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
