package pipedomain

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
)

// githubPattern is a repository on github.com, as a person or an agent clones it.
var githubPattern = regexp.MustCompile(`^(?:(?:https?|git|ssh)://(?:[^@/\s]+@)?github\.com/|git@github\.com[:/])([^/\s]+)/([^/\s]+?)(?:\.git)?/?$`)

// GitHubRepository is the owner/name of a repository on github.com. No other
// provider's pipelines are modelled.
func GitHubRepository(url string) (string, bool) {
	m := githubPattern.FindStringSubmatch(url)
	if m == nil {
		return "", false
	}
	return m[1] + "/" + m[2], true
}

func checkRepository(url string) []refusal.Reason {
	if strings.TrimSpace(url) == "" {
		return []refusal.Reason{{Field: "repository", Words: WordsBlank}}
	}
	if _, ok := GitHubRepository(url); !ok {
		return []refusal.Reason{refusal.Own("repository", "only one on github.com is modelled, such as git@github.com:acme/api.git")}
	}
	return nil
}

// Settings are a source provider's settings, by the names REST gives them.
type Settings map[string]any

// DefaultSettings are those of a new pipeline on GitHub that gives none: what the
// page's example of making one has.
func DefaultSettings() Settings {
	return Settings{
		"trigger_mode":                                  "code",
		"build_pull_requests":                           true,
		"pull_request_branch_filter_enabled":            false,
		"skip_builds_for_existing_commits":              false,
		"skip_pull_request_builds_for_existing_commits": true,
		"build_pull_request_ready_for_review":           false,
		"build_pull_request_labels_changed":             false,
		"build_pull_request_forks":                      false,
		"prefix_pull_request_fork_branch_names":         true,
		"build_branches":                                true,
		"build_tags":                                    false,
		"cancel_deleted_branch_builds":                  false,
		"publish_commit_status":                         true,
		"publish_commit_status_per_step":                false,
		"separate_pull_request_statuses":                false,
		"publish_blocked_as_pending":                    false,
		"use_step_key_as_commit_status":                 false,
		"filter_enabled":                                false,
	}
}

const (
	issueCommandWord  = "issue_comment_command_word"
	reviewCommandWord = "review_comment_command_word"
)

// textSettings are the settings of a pipeline on GitHub that aren't a flag: nil for
// any text, and otherwise the values one may have.
func textSettings() map[string][]string {
	return map[string][]string{
		"filter_condition":                         nil,
		"pull_request_branch_filter_configuration": nil,
		issueCommandWord:                           nil,
		reviewCommandWord:                          nil,
		"issue_comment_match_mode":                 {"exact", "contains"},
		"review_comment_match_mode":                {"exact", "contains"},
		"trigger_mode":                             {"code", "deployment", "fork", "none"},
	}
}

// flagSettings are those that are true or false: for any provider, for Bitbucket
// Cloud and GitHub, for GitHub and its Enterprise, and for GitHub alone, as the
// page's tables have them.
func flagSettings() []string {
	return []string{
		"filter_enabled",

		"build_branches", "build_pull_requests", "build_tags", "ignore_default_branch_pull_requests",
		"publish_commit_status", "publish_commit_status_per_step", "pull_request_branch_filter_enabled",
		"skip_pull_request_builds_for_existing_commits",

		"build_pull_request_base_branch_changed", "build_pull_request_forks", "build_pull_request_labels_changed",
		"build_pull_request_ready_for_review", "build_pull_request_stacks", "build_pull_request_reopened",
		"build_pull_request_edited", "build_pull_request_converted_to_draft", "build_pull_request_review_requested",
		"build_check_run_completed", "build_pull_request_review_submitted", "build_pull_request_review_dismissed",
		"build_release_published", "build_release_created", "build_release_released", "build_issue_comment_created",
		"build_deployment_status_created", "build_pull_request_review_comment_created", "build_pull_request_dequeued",
		"build_create_event", "cancel_deleted_branch_builds", "build_merge_group_checks_requested",
		"cancel_when_merge_group_destroyed", "use_merge_group_base_commit_for_git_diff_base",
		"prefix_pull_request_fork_branch_names", "publish_blocked_as_pending", "separate_pull_request_statuses",
		"build_pull_request_merge_commits", "skip_builds_for_existing_commits", "skip_builds_for_closed_pull_requests",
		"use_step_key_as_commit_status", "prevent_custom_statuses_from_using_buildkite_prefix",

		"github_workflow_access_tokens_enabled", "build_issues",
	}
}

func (s Settings) check() []refusal.Reason {
	var all []refusal.Reason
	texts, flags := textSettings(), flagSettings()
	for _, name := range slices.Sorted(maps.Keys(s)) {
		field, value := "provider_settings."+name, s[name]
		values, isText := texts[name]
		text, given := value.(string)
		_, flag := value.(bool)
		command := name == issueCommandWord || name == reviewCommandWord
		switch {
		case !isText && !slices.Contains(flags, name):
			all = append(all, refusal.Own(field, "isn't among the page's settings of a pipeline on GitHub"))
		case isText && !given && (value != nil || !command):
			all = append(all, refusal.Reason{Field: field, Words: "must be a string"})
		case !isText && !flag:
			all = append(all, refusal.Reason{Field: field, Words: "must be true or false"})
		case values != nil && !slices.Contains(values, text):
			all = append(all, refusal.Reason{Field: field, Words: "is not included in the list"})
		case command && len(strings.Fields(text)) > 1:
			// "Values containing multiple words, such as /bk review, return 422"
			all = append(all, refusal.Reason{Field: field, Words: "must be a single word"})
		}
	}
	return all
}

// With is the settings with others over them. A command word loses the spaces around
// it, and an empty one is none.
func (s Settings) With(given Settings) Settings {
	out := maps.Clone(s)
	maps.Copy(out, given)
	for _, name := range []string{issueCommandWord, reviewCommandWord} {
		if text, ok := out[name].(string); ok {
			out[name] = nil
			if text = strings.TrimSpace(text); text != "" {
				out[name] = text
			}
		}
	}
	return out
}

const (
	fieldTags    = "tags"
	maxTags      = 10
	maxTagLength = 128
)

func checkTags(tags []string) []refusal.Reason {
	var all []refusal.Reason
	if len(tags) > maxTags {
		all = append(all, refusal.Reason{Field: fieldTags, Words: fmt.Sprintf("is too long (maximum is %d tags)", maxTags)})
	}
	for i, tag := range tags {
		switch {
		case len([]rune(tag)) > maxTagLength:
			all = append(all, refusal.Reason{Field: fieldTags, Words: fmt.Sprintf("has one that is too long (maximum is %d characters)", maxTagLength)})
		case strings.TrimSpace(tag) == "" || slices.Contains(tags[:i], tag):
			all = append(all, refusal.Own(fieldTags, "no page says what becomes of an empty one, or of one given twice"))
		}
	}
	return all
}
