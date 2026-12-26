# What is kept of a public repository's exchange (public.sh, docs/public-ci.md),
# after redact.jq. Other people's repositories are read, so a person is a number,
# the same one through a run, and what a question doesn't need is left out:
# - an account that isn't an App's or an organisation's becomes "<user N>", in
#   any string too, and a reference to it only its login and type;
# - a commit is its SHAs and time, a repository its name and whether it is a
#   fork, a title or message its length, a branch that isn't a line of
#   development "<branch>", and the output of a check made by anybody but
#   Buildkite only which members it has;
# - a pull request is its number, times, draft state and head commit, and a
#   commit in a list its SHA and the time it was committed;
# - of the addresses only those a rule could rest on are kept, and of a job's
#   steps those that didn't pass, with how many did.
# $users maps a login to its number. public.sh makes it before the filter runs.
def length_only: if type == "string" then "<\(length) characters>" else . end;
def kept_url: IN("check_suite_url", "check_run_url", "previous_attempt_url", "details_url", "html_url", "target_url", "jobs_url", "run_url");
def line: test("^(main|master|trunk|dev|develop|canary|next|stable|nightly|staging|[0-9.]+(-dev|-stable|\\.x)?|v?[0-9][0-9a-z.]*|release[-/].*|gh-readonly-queue/[^/]+/pr-[0-9]+-[0-9a-f]+)$");
def reduce_one:
  if type != "object" then .
  elif has("login") and has("type") then {login, type} + (if .type == "User" then {} else {id} end)
  elif has("full_name") and has("owner") then {full_name, fork, private}
  elif has("number") and has("head") and has("base") then
    {number, draft, created_at, updated_at, merged_at, head: {sha: .head.sha, repo: .head.repo}}
  elif has("sha") and has("commit") and has("parents") then {sha, commit: {committer: {date: .commit.committer.date}}}
  elif has("tree_id") and has("message") then {id, tree_id, timestamp}
  else
    with_entries(select((.key | endswith("_url") | not) or (.key | kept_url)))
    | if has("display_title") then .display_title |= length_only else . end
    | if has("commit_message") then .commit_message |= length_only else . end
    | if (.head_branch | type) == "string" and (.head_branch | line | not) then .head_branch = "<branch>" else . end
    | if has("pull_requests") then .pull_requests |= (if type == "array" then map({number}) else . end) else . end
    | if (.output | type) == "object" and ((.app.slug // "") | startswith("buildkite") | not) then .output |= map_values(if type == "string" then length_only else . end) else . end
    | if (.steps | type) == "array" then
        .steps |= {passed: map(select(.conclusion == "success")) | length, others: map(select(.conclusion != "success"))}
      else . end
  end;
.response.body |= walk(reduce_one)
| .request.body = null
| walk(if type == "string" then
    reduce ($users | to_entries | sort_by(-(.key | length))[]) as $u (.;
      if ascii_downcase | contains($u.key | ascii_downcase) then
        gsub("(?<![A-Za-z0-9-])" + $u.key + "(?![A-Za-z0-9-])"; "<user \($u.value)>"; "i")
      else . end)
  else . end)
| {kind, reduced: "scripts/capture/public.jq"} + .
