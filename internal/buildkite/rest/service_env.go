package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
)

// jobEnv answers a job's environment, as JSON or as KEY=VALUE lines. It is what the
// control plane makes, "the one returned by the REST and GraphQL APIs", and not what the
// job sees once an agent and its hooks have added to it.
func (s *service) jobEnv(ctx context.Context) error {
	x := exchangeFrom(ctx)
	l, err := s.command(ctx)
	if err != nil {
		return err
	}
	written, err := s.Read.Builds.Env(ctx, l.job.ID)
	if err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	env := map[string]string{}
	var faults []fault
	for _, level := range written { // "values in each successive set take precedence"
		if level == nil {
			continue
		}
		var given kept
		if err := json.Unmarshal(level, &given); err != nil {
			return fmt.Errorf("an environment: %w", err)
		}
		texts, f := given.texts("env")
		maps.Copy(env, texts)
		faults = append(faults, f...)
	}
	if len(faults) > 0 {
		return x.refuse(faults)
	}
	standard, err := s.standardEnv(ctx, l)
	if err != nil {
		return err
	}
	maps.Copy(env, standard)
	form := x.form(formJSON, formText)
	x.after = func(w http.ResponseWriter, _ *http.Request) {
		if form == formJSON {
			writeJSON(w, http.StatusOK, object{"env": env})
			return
		}
		w.Header().Set("Content-Type", formText+"; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, dotenv(env)) // the client has gone
	}
	return nil
}

// standardEnv is "the set of variables provided by Buildkite to every job": those of the
// REST page's example, and those of the pages' list of variables that are "set by
// Buildkite" and that the twin knows (believed, of an answer of the API). An agent's are
// there once one that is named has taken the job.
func (s *service) standardEnv(ctx context.Context, l located) (map[string]string, error) {
	x, p, b, j := exchangeFrom(ctx), l.pipeline, l.build, l.job
	text := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	env := map[string]string{
		"CI": "true", "BUILDKITE": "true",
		"BUILDKITE_ORGANIZATION_ID": x.token.Organization.UUID, "BUILDKITE_ORGANIZATION_SLUG": x.token.Organization.Slug,
		"BUILDKITE_PIPELINE_ID": p.UUID, "BUILDKITE_PIPELINE_NAME": p.Name, "BUILDKITE_PIPELINE_SLUG": p.Slug,
		"BUILDKITE_PIPELINE_DEFAULT_BRANCH": p.DefaultBranch, "BUILDKITE_PIPELINE_PROVIDER": "github",
		"BUILDKITE_REPO": p.Repository, "BUILDKITE_REPO_SSH_HOST": repositoryHost(p),
		"BUILDKITE_BUILD_ID": b.UUID, "BUILDKITE_BUILD_NUMBER": strconv.Itoa(b.Number), "BUILDKITE_BUILD_URL": l.web,
		"BUILDKITE_BRANCH": b.Branch, "BUILDKITE_COMMIT": b.Commit, "BUILDKITE_MESSAGE": text(b.Message), "BUILDKITE_SOURCE": b.Source,
		"BUILDKITE_BUILD_CREATOR": b.Creator.Name, "BUILDKITE_BUILD_CREATOR_EMAIL": b.Creator.Email,
		"BUILDKITE_JOB_ID": j.UUID, "BUILDKITE_STEP_ID": j.StepUUID, "BUILDKITE_LABEL": text(j.Label),
		"BUILDKITE_COMMAND": text(j.Command), "BUILDKITE_ARTIFACT_PATHS": text(j.ArtifactPaths),
		// Of what the twin's builds aren't yet, as the list has them: false, or "".
		"BUILDKITE_TAG": "", "BUILDKITE_PULL_REQUEST": "false", "BUILDKITE_PULL_REQUEST_BASE_BRANCH": "", "BUILDKITE_PULL_REQUEST_REPO": "",
		"BUILDKITE_REBUILT_FROM_BUILD_ID": "", "BUILDKITE_REBUILT_FROM_BUILD_NUMBER": "",
		"BUILDKITE_TRIGGERED_FROM_BUILD_ID": "", "BUILDKITE_TRIGGERED_FROM_BUILD_NUMBER": "", "BUILDKITE_TRIGGERED_FROM_BUILD_PIPELINE_SLUG": "",
		"BUILDKITE_RETRY_COUNT": strconv.Itoa(j.Attempt), "BUILDKITE_TIMEOUT": "false",
	}
	if j.Timeout > 0 {
		env["BUILDKITE_TIMEOUT"] = strconv.Itoa(j.Timeout)
	}
	if b.RebuiltFrom != nil {
		env["BUILDKITE_REBUILT_FROM_BUILD_ID"], env["BUILDKITE_REBUILT_FROM_BUILD_NUMBER"] = b.RebuiltFrom.UUID, strconv.Itoa(b.RebuiltFrom.Number)
	}
	// Its teams' variable isn't there, as teams aren't modelled.
	if j.Unblocker != nil {
		env["BUILDKITE_UNBLOCKER"], env["BUILDKITE_UNBLOCKER_EMAIL"], env["BUILDKITE_UNBLOCKER_ID"] = j.Unblocker.Name, j.Unblocker.Email, j.Unblocker.UUID
	}
	if j.Key != nil {
		env["BUILDKITE_STEP_KEY"] = *j.Key
	}
	if j.Cluster != nil && j.Queue != nil { // "only if the build has an associated cluster_queue"
		c, err := s.Read.Pipelines.Cluster(ctx, x.token.Organization.ID, *j.Cluster)
		if err != nil {
			return nil, fmt.Errorf("a job's cluster: %w", err)
		}
		env["BUILDKITE_CLUSTER_ID"], env["BUILDKITE_CLUSTER_NAME"], env["BUILDKITE_COMPUTE_TYPE"] = c.UUID, c.Name, "self-hosted"
	}
	if j.Agent != nil {
		agents, err := s.Read.Builds.AgentsByID(ctx, []int64{*j.Agent})
		if err != nil {
			return nil, err //nolint:wrapcheck // it says what it is
		}
		a := agents[*j.Agent]
		env["BUILDKITE_AGENT_ID"], env["BUILDKITE_AGENT_NAME"] = a.UUID, a.Name
		for _, tag := range a.Tags { // LOCAL=true, in the example, of a tag local=true
			name, value, _ := strings.Cut(tag, "=")
			env["BUILDKITE_AGENT_META_DATA_"+variable(name)] = value
		}
	}
	return env, nil
}

// variable is a tag's name as part of a variable's: in capitals, with _ for what a
// variable's can't have (believed).
func variable(tag string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, strings.ToUpper(tag))
}

// repositoryHost is the host of git@github.com:acme/api.git or of a URL.
func repositoryHost(p pipedomain.Pipeline) string {
	if u, err := url.Parse(p.Repository); err == nil && u.Host != "" {
		return u.Hostname()
	}
	host, _, _ := strings.Cut(p.Repository, ":")
	_, host, _ = strings.Cut(host, "@")
	return host
}

// dotenv is variables "in a KEY=VALUE format suitable for parsing by tools such as
// dotenv", by their names. A value that such a tool wouldn't read as it stands is in
// double quotes, with a line's end as \n (believed).
func dotenv(env map[string]string) string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(env)) {
		value := env[name]
		if strings.ContainsAny(value, "\n\r\"'#$\\ \t`") {
			value = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`, "\r", `\r`).Replace(value) + `"`
		}
		b.WriteString(name + "=" + value + "\n")
	}
	return b.String()
}
