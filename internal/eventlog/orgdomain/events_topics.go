package orgdomain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TypeRepoTopicsReplaced is a repository's topics being replaced (card 074).
const TypeRepoTopicsReplaced eventlog.Type = "repo_topics_replaced"

func topicsPayloads() []eventlog.Payload {
	return []eventlog.Payload{RepoTopicsReplaced{}}
}

// Topic rules, believed from GitHub's docs ("Classifying your repository with
// topics"): a topic is lowercase letters, digits and hyphens, starts with a
// letter or digit, and is at most MaxTopicLength characters; a repository
// has at most MaxTopics. org-writes.sh records an invalid topic refused.
const (
	MaxTopicLength = 50
	MaxTopics      = 20
)

// RepoTopicsReplaced is someone with maintain on a repository replacing its
// topics with Names, in order: the whole list, as both APIs replace it (REST's
// PUT /repos/{owner}/{repo}/topics, GraphQL's updateTopics). An empty list
// clears them. Names are as GitHub saves them (TopicNames: lowercase, each
// once); a name that isn't is refused, so a seed says what GitHub would
// keep.
//
// believed: maintain is enough (GitHub's table of repository roles gives
// "Manage topics" to maintain and admin), and an archived repository's
// topics can't change, as nothing else of it can.
type RepoTopicsReplaced struct {
	Repo  string   `json:"repo"`
	Names []string `json:"names"`
}

// EventType implements eventlog.Payload.
func (RepoTopicsReplaced) EventType() eventlog.Type { return TypeRepoTopicsReplaced }

func (p RepoTopicsReplaced) check(d *Domain, ev eventlog.Event) error {
	if err := d.requireActor(ev); err != nil {
		return err
	}
	r, err := d.repo(p.Repo)
	if err != nil {
		return err
	}
	if !d.acting(ev, r).AtLeast(Maintain) {
		return fmt.Errorf("%w: %q can't manage %s's topics", eventlog.ErrNotAllowed, ev.Actor, r.fullName())
	}
	if r.archived {
		return fmt.Errorf("%w: %s is archived", eventlog.ErrNotAllowed, r.fullName())
	}
	if bad := InvalidTopicNames(p.Names); len(bad) > 0 {
		return fmt.Errorf("%w: topics %q (want lowercase letters, digits and hyphens, starting with a letter or digit, at most %d characters)", eventlog.ErrInvalid, bad, MaxTopicLength)
	}
	if got := TopicNames(p.Names); !slices.Equal(got, p.Names) {
		return fmt.Errorf("%w: topics %q are not as GitHub saves them (%q)", eventlog.ErrInvalid, p.Names, got)
	}
	if len(p.Names) > MaxTopics {
		return fmt.Errorf("%w: %d topics (at most %d)", eventlog.ErrInvalid, len(p.Names), MaxTopics)
	}
	return nil
}

func (RepoTopicsReplaced) apply(*Domain, eventlog.Event) {}

// TopicNames is names as GitHub saves them: lowercase, each once, in the
// order first given (believed: REST's description says topic names are saved
// as lowercase; that a repeat is dropped rather than refused is a guess
// org-writes.sh doesn't settle).
func TopicNames(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n = strings.ToLower(n); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// InvalidTopicNames are the names, as given, that aren't topics once
// lowercased: GraphQL's invalidTopicNames, and what REST's 422 names.
func InvalidTopicNames(names []string) []string {
	var bad []string
	for _, n := range names {
		if !ValidTopic(strings.ToLower(n)) {
			bad = append(bad, n)
		}
	}
	return bad
}

// ValidTopic reports whether name is a topic as GitHub allows one.
func ValidTopic(name string) bool {
	if name == "" || len(name) > MaxTopicLength || name[0] == '-' {
		return false
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}
