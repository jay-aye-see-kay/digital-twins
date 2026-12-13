package lab

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// CapWrites is the repository org-writes.sh's create piece makes, its repo,
// teams and delete pieces use, and its delete piece deletes.
const CapWrites = Org + "/cap-writes"

// dec10 and dec13 are moments on 2026-12-10 and 2026-12-13, UTC.
func dec10(hour, minute, second int) time.Time {
	return time.Date(2026, time.December, 10, hour, minute, second, 0, time.UTC)
}

func dec13(hour, minute, second int) time.Time {
	return time.Date(2026, time.December, 13, hour, minute, second, 0, time.UTC)
}

// The org-writes chapters tell each write GitHub answered with a 2xx at the
// answer's Date. A write that changed nothing (a second PUT of the same
// public membership, PATCH /orgs/{org} with {}, a second DELETE of a block
// or a collaborator that is already gone) is no event. What the script did
// off the record (its undo, restore_profile) is told a second after its
// piece's last step.

// orgWritesPartial is captures/20261210T031502Z-org-writes: the members
// pass in 2022-11-28, then the repository creations, refused by GitHub's
// content-creation limit at admin's third creation request (03:20:33).
// The script's EXIT trap deleted the two repositories at once, off the
// record (the moment isn't recorded; the 404s at 03:20:33 came seconds
// before).
func orgWritesPartial() []act {
	const (
		w1 = "cap-w-20261210t031502z-1"
		u1 = "cap-u-20261210t031502z-1"
	)
	return slices.Concat(
		membersPass(dec10, [5][3]int{{3, 15, 14}, {3, 15, 22}, {3, 15, 55}, {3, 16, 19}, {3, 18, 21}}, [3]int{3, 18, 45}),
		[]act{
			{dec10(3, 19, 25), func(w *story.World) {
				w.Do(Admin, orgdomain.RepoCreated{
					Owner: Org, Name: w1, Visibility: orgdomain.Private, AutoInit: true,
					Description: captureRepoDescription, HasWiki: new(true),
				})
			}},
			{dec10(3, 20, 29), func(w *story.World) {
				w.Do(Admin, orgdomain.RepoCreated{
					Owner: Admin, Name: u1, Visibility: orgdomain.Private, AutoInit: true,
					Description: captureRepoDescription,
				})
			}},
			// GitHub's content-creation limit refused the next request, a
			// second creation of u1 (074, 03:20:33), before checking the name:
			// a one-call rule, cleared after it, so no later replay meets it.
			{dec10(3, 20, 30), func(w *story.World) {
				w.Do(orgdomain.HarnessActor, faultdomain.FaultScripted{
					Method: http.MethodPost, Path: "/user/repos", Times: new(1), Effect: faultdomain.ContentCreationLimit,
				})
			}},
			{dec10(3, 20, 34), func(w *story.World) {
				w.Do(orgdomain.HarnessActor, faultdomain.FaultsCleared{})
				w.Do(Admin, orgdomain.RepoDeleted{Repo: Org + "/" + w1})
				w.Do(Admin, orgdomain.RepoDeleted{Repo: Admin + "/" + u1})
			}},
		},
	)
}

// membersPass is the members pass's writes: alpha made an owner and a
// member again, her membership publicised and concealed (admin's DELETE
// of it, between, is told as nothing: no read tells whether it concealed
// it, and alpha's own DELETE comes 8 s later), and the org's profile
// edited and restored. at gives the day; the moments are, in order, the
// two role changes, the publicising, the concealing and the profile edit,
// then the restore.
func membersPass(at func(h, m, s int) time.Time, t [5][3]int, restore [3]int) []act {
	m := func(i int) time.Time { return at(t[i][0], t[i][1], t[i][2]) }
	return []act{
		{m(0), func(w *story.World) {
			w.Do(Admin, orgdomain.MemberRoleChanged{Org: Org, Member: Alpha, Role: orgdomain.RoleAdmin})
		}},
		{m(1), func(w *story.World) {
			w.Do(Admin, orgdomain.MemberRoleChanged{Org: Org, Member: Alpha, Role: orgdomain.RoleMember})
		}},
		{m(2), func(w *story.World) { w.Do(Alpha, orgdomain.MembershipPublicised{Org: Org, Member: Alpha}) }},
		{m(3), func(w *story.World) { w.Do(Alpha, orgdomain.MembershipConcealed{Org: Org, Member: Alpha}) }},
		{m(4), func(w *story.World) {
			w.Do(Admin, orgdomain.OrgProfileChanged{Org: Org, Description: new("Capture, edited."), Location: new("Capture")})
		}},
		{at(restore[0], restore[1], restore[2]), func(w *story.World) {
			w.Do(Admin, orgdomain.OrgProfileChanged{Org: Org, Description: new(orgDescription), Location: new("")})
		}},
	}
}

// orgWritesMembers2 is captures/20261213T131131Z-org-writes-members-2.
func orgWritesMembers2() []act {
	return membersPass(dec13, [5][3]int{{13, 11, 42}, {13, 11, 51}, {13, 12, 24}, {13, 12, 48}, {13, 14, 49}}, [3]int{13, 15, 13})
}

// orgWritesCreate is captures/20261213T131526Z-org-writes-create: admin
// creates cap-writes (in 2026-03-10), after the refusals.
func orgWritesCreate() []act {
	return []act{
		{dec13(13, 16, 1), func(w *story.World) {
			w.Do(Admin, orgdomain.RepoCreated{
				Owner: Org, Name: "cap-writes", Visibility: orgdomain.Private, AutoInit: true,
				Description: captureRepoDescription, HasWiki: new(true),
			})
		}},
	}
}

// repoPass is the repo pieces' writes on cap-writes, at t: the moments of
// the steps in order (see orgWritesRepo1).
func repoPass(t []time.Time) []act {
	no, yes := false, true
	r := CapWrites
	do := func(actor string, ps ...eventlog.Payload) func(w *story.World) {
		return func(w *story.World) {
			for _, p := range ps {
				w.Do(actor, p)
			}
		}
	}
	return []act{
		{t[0], do(Admin, orgdomain.RepoSettingsChanged{
			Repo: r, Description: new("Capture repository, edited."), Homepage: new("https://example.com/capture"),
			HasIssues: &no, HasProjects: &no,
		})},
		// {"has_issues":"yes"} was answered 200: GitHub reads a string as true.
		{t[1], do(Admin, orgdomain.RepoSettingsChanged{Repo: r, HasIssues: &yes})},
		{t[2], do(Admin, orgdomain.RepoArchived{Repo: r})},
		{t[3], do(Admin, orgdomain.RepoUnarchived{Repo: r})},
		{t[4], do(Admin, orgdomain.RepoVisibilityChanged{Repo: r, Visibility: orgdomain.Public})},
		{t[5], do(Admin, orgdomain.RepoVisibilityChanged{Repo: r, Visibility: orgdomain.Private})},
		{t[6], do(Admin, orgdomain.RepoTopicsReplaced{Repo: r, Names: []string{"ghtwin", "capture"}})},
		{t[7], do(Admin, orgdomain.RepoTopicsReplaced{Repo: r, Names: []string{"capture", "ghtwin"}})},
		{t[8], do(Admin, orgdomain.RepoTopicsReplaced{Repo: r, Names: []string{}})},
		{t[9], do(Admin, orgdomain.CollaboratorAdded{Repo: r, User: Bravo, Permission: orgdomain.Write})},
		{t[10], do(Admin, orgdomain.CollaboratorPermissionChanged{Repo: r, User: Bravo, Permission: orgdomain.Maintain})},
		{t[11], do(Admin, orgdomain.CollaboratorRemoved{Repo: r, User: Bravo})},
		{t[12], do(Admin, orgdomain.CollaboratorInvited{Repo: r, User: Charlie, Permission: orgdomain.Read})},
		{t[13], do(Charlie, orgdomain.CollaboratorInvitationDeclined{Repo: r, User: Charlie})},
		{t[14], do(Admin, orgdomain.CollaboratorInvited{Repo: r, User: Charlie, Permission: orgdomain.Write})},
		// t[15] is PATCH .../invitations/{id} with {"permissions":"write"},
		// what it already was: no change, so no event.
		{t[16], do(Admin, orgdomain.CollaboratorInvitationRemoved{Repo: r, User: Charlie})},
		{t[17], do(Admin, orgdomain.CollaboratorInvited{Repo: r, User: Charlie, Permission: orgdomain.Read})},
		{t[18], do(Charlie, orgdomain.CollaboratorInvitationAccepted{Repo: r, User: Charlie})},
		{t[19], do(Admin, orgdomain.OutsideCollaboratorRemoved{Org: Org, User: Charlie})},
		{t[20], do(Alpha, orgdomain.RepoSubscriptionSet{Repo: r, State: orgdomain.Subscribed})},
		{t[21], do(Alpha, orgdomain.RepoSubscriptionSet{Repo: r, State: orgdomain.Unsubscribed})},
		{t[22], do(Alpha, orgdomain.RepoStarred{Repo: r})},
		{t[23], do(Alpha, orgdomain.RepoUnstarred{Repo: r})},
		{t[24], do(Alpha, orgdomain.UserFollowed{Login: Alpha, Target: Bravo})},
		{t[25], do(Alpha, orgdomain.UserUnfollowed{Login: Alpha, Target: Bravo})},
		{t[26], do(Admin, orgdomain.RepoSettingsChanged{
			Repo: r, Description: new(captureRepoDescription), Homepage: new(""), HasIssues: &yes, HasProjects: &yes,
		})},
	}
}

// captureRepoDescription is the description the capture scripts give
// the repositories they make.
const captureRepoDescription = "Capture repository."

// times is moments on day at, each written hhmmss.
func times(at func(h, m, s int) time.Time, hms ...int) []time.Time {
	out := make([]time.Time, len(hms))
	for i, t := range hms {
		out[i] = at(t/10000, t/100%100, t%100)
	}
	return out
}

// orgWritesRepo1 is captures/20261213T131646Z-org-writes-repo-1 (2022-11-28).
func orgWritesRepo1() []act {
	return repoPass(times(dec13,
		131658, 131705, 131721, 131738, 131746, 131753,
		131810, 131834, 131842, 131858, 131906, 131921,
		131938, 131953, 132001, 132009, 132033, 132049,
		132105, 132129, 132209, 132225, 132234, 132249,
		132258, 132314, 132321,
	))
}

// orgWritesRepo2 is captures/20261213T132332Z-org-writes-repo-2 (2026-03-10).
func orgWritesRepo2() []act {
	return repoPass(times(dec13,
		132343, 132352, 132408, 132424, 132432, 132440,
		132455, 132519, 132528, 132544, 132552, 132607,
		132623, 132640, 132648, 132656, 132720, 132737,
		132753, 132817, 132857, 132913, 132922, 132938,
		132945, 133002, 133009,
	))
}

// teamPass is the teams pieces' writes: alpha (a plain member) creates a
// team, admin a closed team with a closed child, alpha joins the parent,
// the parent is granted cap-writes (push, then admin) and loses it (alpha's
// DELETE, as a member of the team, was answered 204; admin's then found
// nothing to remove), alpha leaves, the teams are deleted, and alpha
// deletes her own team. run is the run's lower-cased stamp and n the API
// version's number, as the team names carry them; t the moments.
func teamPass(run string, n string, t []time.Time, alphaKeeps bool) []act {
	mine := "cap-team-" + run + "-" + n + "-alpha"
	parent := "cap-team-" + run + "-" + n
	child := "cap-child-" + run + "-" + n
	ps := orgdomain.TeamClosed
	acts := make([]act, 0, 11)
	acts = append(acts,
		act{t[0], func(w *story.World) { w.Do(Alpha, orgdomain.TeamCreated{Org: Org, Name: mine}) }},
		act{t[1], func(w *story.World) {
			w.Do(Admin, orgdomain.TeamCreated{Org: Org, Name: parent, Description: "Capture team.", Privacy: ps})
		}},
		act{t[2], func(w *story.World) {
			w.Do(Admin, orgdomain.TeamCreated{Org: Org, Name: child, Privacy: ps, Parent: orgdomain.TeamSlug(parent)})
		}},
		act{t[3], func(w *story.World) {
			w.Do(Admin, orgdomain.TeamMemberAdded{Org: Org, Team: orgdomain.TeamSlug(parent), Member: Alpha, Role: orgdomain.TeamMember})
		}},
		act{t[4], func(w *story.World) {
			w.Do(Admin, orgdomain.TeamRepoAdded{Org: Org, Team: orgdomain.TeamSlug(parent), Repo: CapWrites, Permission: orgdomain.Write})
		}},
		act{t[5], func(w *story.World) {
			w.Do(Admin, orgdomain.TeamRepoAdded{Org: Org, Team: orgdomain.TeamSlug(parent), Repo: CapWrites, Permission: orgdomain.Admin})
		}},
		act{t[6], func(w *story.World) {
			w.Do(Alpha, orgdomain.TeamRepoRemoved{Org: Org, Team: orgdomain.TeamSlug(parent), Repo: CapWrites})
		}},
		act{t[7], func(w *story.World) {
			w.Do(Admin, orgdomain.TeamMemberRemoved{Org: Org, Team: orgdomain.TeamSlug(parent), Member: Alpha})
		}},
		act{t[8], func(w *story.World) { w.Do(Admin, orgdomain.TeamDeleted{Org: Org, Team: orgdomain.TeamSlug(child)}) }},
		act{t[9], func(w *story.World) { w.Do(Admin, orgdomain.TeamDeleted{Org: Org, Team: orgdomain.TeamSlug(parent)}) }},
	)
	who := Alpha
	if alphaKeeps {
		// teams-1 left alpha's team behind; admin deleted it by hand
		// afterwards, off the record.
		who = Admin
	}
	return append(acts, act{t[10], func(w *story.World) {
		w.Do(who, orgdomain.TeamDeleted{Org: Org, Team: orgdomain.TeamSlug(mine)})
	}})
}

// orgWritesTeams1 is captures/20261213T133020Z-org-writes-teams-1
// (2022-11-28). Admin deleted alpha's team by hand at 13:35:38Z, just
// after blocks-2 (to the second or so).
func orgWritesTeams1() []act {
	return teamPass("20261213t133020z", "1", times(dec13,
		133024, 133045, 133113, 133130, 133138, 133146,
		133211, 133228, 133244, 133252, 133538,
	), true)
}

// orgWritesTeams2 is captures/20261213T134125Z-org-writes-teams-2
// (2026-03-10).
func orgWritesTeams2() []act {
	return teamPass("20261213t134125z", "2", times(dec13,
		134129, 134149, 134218, 134235, 134243, 134251,
		134315, 134330, 134346, 134354, 134403,
	), false)
}

// blocksPass is the blocks pieces' writes: bravo blocks charlie and
// unblocks him. Admin's DELETE of the organisation's block of bravo (who
// isn't blocked: the PUT was refused) was answered 204 and is no event.
func blocksPass(block, unblock time.Time) []act {
	return []act{
		{block, func(w *story.World) { w.Do(Bravo, orgdomain.UserBlocked{Blocker: Bravo, User: Charlie}) }},
		{unblock, func(w *story.World) { w.Do(Bravo, orgdomain.UserUnblocked{Blocker: Bravo, User: Charlie}) }},
	}
}

// orgWritesBlocks1 is captures/20261213T133258Z-org-writes-blocks-1.
func orgWritesBlocks1() []act { return blocksPass(dec13(13, 33, 41), dec13(13, 34, 5)) }

// orgWritesBlocks2 is captures/20261213T133420Z-org-writes-blocks-2.
func orgWritesBlocks2() []act { return blocksPass(dec13(13, 35, 4), dec13(13, 35, 28)) }

// profilePass is the profile pieces' writes: alpha's profile edited, her
// bio set to "5" ({"bio":5} was answered 200: GitHub takes the number as
// a string), her primary address made public and private again, a key and
// a signing key added and deleted, and a social account linked twice
// (the second POST was answered 201 too, and changed nothing) and
// unlinked. restore_profile then put her profile back, off the record.
func profilePass(n string, key string, t []time.Time) []act {
	account := "https://bsky.app/profile/ghtwin-alpha.test"
	title := "Capture " + n
	return []act{
		{t[0], func(w *story.World) {
			w.Do(Alpha, orgdomain.UserProfileChanged{Login: Alpha, Bio: new("Capture, edited."), Blog: new("https://example.com/alpha")})
		}},
		{t[1], func(w *story.World) { w.Do(Alpha, orgdomain.UserProfileChanged{Login: Alpha, Bio: new("5")}) }},
		{t[2], func(w *story.World) {
			w.Do(Alpha, orgdomain.UserEmailVisibilitySet{Login: Alpha, Visibility: orgdomain.EmailPublic})
		}},
		{t[3], func(w *story.World) {
			w.Do(Alpha, orgdomain.UserEmailVisibilitySet{Login: Alpha, Visibility: orgdomain.EmailPrivate})
		}},
		// Removed by their text, not their IDs, which move when another
		// capture's replay lands writes elsewhere in the order.
		{t[4], func(w *story.World) { w.Existing(Alpha).SSHKey(orgdomain.SSHAuthentication, title, key) }},
		{t[5], func(w *story.World) { w.Existing(Alpha).RemoveSSHKeyText(orgdomain.SSHAuthentication, key) }},
		{t[6], func(w *story.World) { w.Existing(Alpha).SSHKey(orgdomain.SSHSigning, title, key) }},
		{t[7], func(w *story.World) { w.Existing(Alpha).RemoveSSHKeyText(orgdomain.SSHSigning, key) }},
		{t[8], func(w *story.World) { w.Existing(Alpha).SocialAccount(account) }},
		{t[9], func(w *story.World) { w.Existing(Alpha).RemoveSocialAccount(account) }},
		{t[9].Add(time.Second), func(w *story.World) {
			w.Do(Alpha, orgdomain.UserProfileChanged{Login: Alpha, Bio: new(personaBio), Blog: new("")})
		}},
	}
}

// orgWritesProfile1 is captures/20261213T133605Z-org-writes-profile-1.
func orgWritesProfile1() []act {
	return profilePass("1", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPw0+nZybiDStUDrBOsx0nh8irjAtp4o6z6vYLcopJtm", times(dec13,
		133609, 133626, 133642, 133650, 133706, 133737,
		133753, 133801, 133809, 133826,
	))
}

// orgWritesProfile2 is captures/20261213T133841Z-org-writes-profile-2.
func orgWritesProfile2() []act {
	return profilePass("2", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILSby06/lRvHL1hj8Ch8WIm5e1vEpifgi6Vwpf9OH+tf", times(dec13,
		133845, 133901, 133918, 133926, 133942, 134013,
		134029, 134037, 134046, 134103,
	))
}

// orgWritesGraphQL is captures/20261213T170131Z-org-writes-graphql: the
// mutations on cap-writes and alpha's status. Its last step, admin's
// createRepository, was refused by GitHub's limit on new repositories, so
// nothing was created.
func orgWritesGraphQL() []act {
	no := false
	expires := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	one := func(actor string, p eventlog.Payload) func(w *story.World) {
		return func(w *story.World) { w.Do(actor, p) }
	}
	return []act{
		{dec13(17, 1, 53), one(Admin, orgdomain.RepoSettingsChanged{
			Repo: CapWrites, Description: new("Capture, edited."), Homepage: new("https://example.com/g"),
			HasIssues: &no, HasWiki: &no,
		})},
		// 015, archiving it again, and 011 and 022, changing nothing, are no
		// events.
		{dec13(17, 2, 17), one(Admin, orgdomain.RepoArchived{Repo: CapWrites})},
		{dec13(17, 2, 33), one(Admin, orgdomain.RepoUnarchived{Repo: CapWrites})},
		{dec13(17, 3, 5), one(Alpha, orgdomain.RepoStarred{Repo: CapWrites})},
		{dec13(17, 3, 13), one(Alpha, orgdomain.RepoUnstarred{Repo: CapWrites})},
		{dec13(17, 3, 37), one(Alpha, orgdomain.UserFollowed{Login: Alpha, Target: Bravo})},
		{dec13(17, 3, 45), one(Alpha, orgdomain.UserUnfollowed{Login: Alpha, Target: Bravo})},
		{dec13(17, 4, 9), one(Alpha, orgdomain.UserStatusChanged{
			Login: Alpha, Emoji: ":books:", Message: "Capturing", LimitedAvailability: true, ExpiresAt: &expires, Org: Org,
		})},
		{dec13(17, 4, 18), one(Alpha, orgdomain.UserStatusChanged{Login: Alpha, Message: strings.Repeat("x", 81)})},
		{dec13(17, 4, 26), one(Alpha, orgdomain.UserStatusChanged{Login: Alpha})},
		// GitHub still refused admin's createRepository (044), 3.5 hours
		// after the last of the run's creates: a one-call rule, cleared
		// after it, so no later replay meets it.
		{dec13(17, 4, 30), func(w *story.World) {
			w.Do(orgdomain.HarnessActor, faultdomain.FaultScripted{
				Operation: "Create", Times: new(1), Effect: faultdomain.RepositoryCreationLimit,
			})
		}},
		{dec13(17, 4, 50), func(w *story.World) { w.Do(orgdomain.HarnessActor, faultdomain.FaultsCleared{}) }},
	}
}

// orgWritesDelete is captures/20261213T170509Z-org-writes-delete: admin
// deletes cap-writes (in 2026-03-10).
func orgWritesDelete() []act {
	return []act{
		{dec13(17, 5, 22), func(w *story.World) { w.Do(Admin, orgdomain.RepoDeleted{Repo: CapWrites}) }},
	}
}

// search is captures/20261213T180723Z-search (card 071's believed rules,
// recorded by card 049). GitHub had flagged admin by then: every one of
// admin's repository searches was a 422 "User flagged as spammy.", and user
// search no longer found it (docs/test-org.md). The flag is told at the
// start of the run, the latest it can have happened; the twin's flag only
// refuses an invitation, which nothing here asks. Then alpha's star of
// sandbox-a and its undoing, for the search lag.
// searchDelay is the lab's search_delay from the search chapter on: the
// index had alpha's star 6 s after it and not in the same second, and still
// had it in the second of the unstar (search 082 to 088), so the lag is 1 to
// 6 s. Earlier chapters keep 0: no capture before it shows search lagging
// (docs/consistency.md#search).
const searchDelay = 5

func search() []act {
	one := func(actor string, p eventlog.Payload) func(w *story.World) {
		return func(w *story.World) { w.Do(actor, p) }
	}
	return []act{
		{dec13(18, 7, 23), func(w *story.World) {
			w.Do(orgdomain.HarnessActor, orgdomain.UserFlagged{Login: Admin})
			delay := searchDelay
			w.Do(orgdomain.HarnessActor, consistdomain.ConsistencySet{SearchDelay: &delay})
		}},
		{dec13(18, 12, 5), one(Alpha, orgdomain.RepoStarred{Repo: SandboxA})},
		{dec13(18, 12, 43), one(Alpha, orgdomain.RepoUnstarred{Repo: SandboxA})},
	}
}
