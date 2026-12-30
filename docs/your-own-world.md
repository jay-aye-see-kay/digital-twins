# A world of your own

> How to give a twin the people, repositories, pipelines or packages that your test needs: make them over the API and save the result, or write a file of events by hand. A small world to copy for each twin, how time goes, and what a mistake looks like.

**Being replaced** ([one state](one-state.md)): a twin on the new engine, npm's so far, gives no events back, so saving what you did waits for [snapshots](one-state.md#snapshots), and a line can't be ahead of the clock: it moves it.

A twin's world is a list of events, each something that somebody did. A file of them, one JSON object a line, is a **seed**: `-seed-file` loads it, and `GET /_twin/events` gives the whole world back as one. So there are two ways, and they mix.

- **Do it, and save it.** Start with a small seed or an example world, use the API as your consumer would, and save. Nothing to look up, and the easiest for what is awkward to write, such as a package's tarball.
- **Write it.** Better for a world that a test's reader should understand, as the file says who did what, and when.

Each twin has a catalogue of its events, with what each may have and an example of many: [`github-twin`'s](events-github.md), [`buildkite-twin`'s](events-buildkite.md) and [`npm-twin`'s](events-npm.md). To see how the twin would write something, do it over the API and look at the end of `GET /_twin/events`.

The commands below run from the root of this repository, as written. With a [released binary](https://github.com/jay-aye-see-kay/digital-twins/releases), say `github-twin` for `go run ./cmd/github-twin`. In a container, [mount the file](../README.md#running-the-github-twin).

## A line of a seed

```json
{
  "at": "2026-01-05T09:00:00Z",
  "actor": "ada",
  "type": "org_created",
  "payload": { "login": "initech" }
}
```

- **`at`**: whole seconds, in UTC, and never before the line above. Several may share a second.
- **`actor`**: who did it. On GitHub and npm it is a login, on Buildkite an email address. `twin` is you, the harness, for what nobody there does: the rules of runners, a plan, a limit.
- **`type`** and **`payload`**: from the catalogue. What an event needs has to be there by then: the user before their organisation, the repository before its push.
- **`seq`**, the line's number, is in a file that the twin saved. Leave it out of one that you write. IDs are made from it, so a line put in the middle changes the IDs of what comes after.

A token is an event too, and any word will do: `ada-token`. Use nothing real.

## For the GitHub twin

An organisation with one repository, whose workflow runs its tests, a branch with a change, and a pull request:

    cat > world.jsonl <<'END'
    {"at":"2026-01-05T09:00:00Z","actor":"ada","type":"user_created","payload":{"login":"ada"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ben","type":"user_created","payload":{"login":"ben"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada","type":"token_issued","payload":{"token":"ada-token","login":"ada","scopes":["repo","admin:org"]}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada","type":"org_created","payload":{"login":"initech"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada","type":"repo_created","payload":{"owner":"initech","name":"web","visibility":"public","auto_init":true}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada","type":"collaborator_added","payload":{"repo":"initech/web","user":"ben","permission":"write"}}
    {"at":"2026-01-05T09:00:00Z","actor":"twin","type":"runner_scripted","payload":{"run_for":60,"outcome":{"conclusion":"success","log":"ok\n"}}}
    {"at":"2026-01-05T09:05:00Z","actor":"ada","type":"commits_pushed","payload":{"repo":"initech/web","branch":"main","commits":[{"message":"Add CI","files":[{"path":".github/workflows/ci.yml","content":"name: CI\non: [push, pull_request]\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"}]}]}}
    {"at":"2026-01-06T10:00:00Z","actor":"ben","type":"commits_pushed","payload":{"repo":"initech/web","branch":"hello","from":"main","commits":[{"message":"Say hello","files":[{"path":"hello.txt","content":"Hello\n"}]}]}}
    {"at":"2026-01-06T10:01:00Z","actor":"ben","type":"pr_opened","payload":{"repo":"initech/web","title":"Say hello","base":"main","head":"hello"}}
    END
    go run ./cmd/github-twin -seed-file world.jsonl

A repository's first push comes a few seconds after it was made, as GitHub sets it up first. In another terminal, look at the pull request, let its tests run, and approve and merge it:

    curl -s -H 'Authorization: Bearer ada-token' localhost:8080/repos/initech/web/pulls/1
    curl -s localhost:8080/_twin/clock -d '{"advance":"2m"}'
    curl -s -H 'Authorization: Bearer ada-token' localhost:8080/repos/initech/web/commits/hello/check-runs
    curl -s -H 'Authorization: Bearer ada-token' localhost:8080/repos/initech/web/pulls/1/reviews -d '{"event":"APPROVE"}'
    curl -s -X PUT -H 'Authorization: Bearer ada-token' localhost:8080/repos/initech/web/pulls/1/merge -d '{}'

What you did is in the world now. Save it, and the twin can start from there:

    curl -s localhost:8080/_twin/events > merged.jsonl

Stop it, and start it again:

    go run ./cmd/github-twin -seed-file merged.jsonl

The pull request is merged, by the same IDs and at the same time. The twin's clock [goes on from where it was](server.md#a-saved-log), as the last line says:

    curl -s -H 'Authorization: Bearer ada-token' localhost:8080/repos/initech/web/pulls/1

More: [the example world](base-world.md), its people and their tokens, [stories](base-world.md#boundary-stories) for pages, ties and merge conflicts, and [Apps](server.md#apps).

## For the Buildkite twin

A user, a token, a queue and a pipeline, with a rule that every job passes:

    cat > pipelines.jsonl <<'END'
    {"at":"2026-01-05T09:00:00Z","actor":"ada@initech.test","type":"user_created","payload":{"email":"ada@initech.test","name":"Ada"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada@initech.test","type":"organization_created","payload":{"slug":"initech","name":"Initech"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada@initech.test","type":"api_token_issued","payload":{"token":"ada-token","user":"ada@initech.test","organization":"initech","description":"A test's","scopes":["read_builds","write_builds","read_pipelines","read_build_logs"]}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada@initech.test","type":"cluster_created","payload":{"organization":"initech","name":"Default cluster"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada@initech.test","type":"queue_created","payload":{"organization":"initech","cluster":"Default cluster","key":"default"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada@initech.test","type":"cluster_updated","payload":{"organization":"initech","cluster":"Default cluster","default_queue":"default"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada@initech.test","type":"pipeline_created","payload":{"organization":"initech","name":"Web","cluster":"Default cluster","repository":"git@github.com:initech/web.git","configuration":"steps:\n  - label: Tests\n    key: tests\n    command: make test\n  - wait\n  - label: Package\n    command: make package\n"}}
    {"at":"2026-01-05T09:00:00Z","actor":"twin","type":"runner_scripted","payload":{"run_for":1,"outcome":{"exit_status":0,"log":"ok\n"}}}
    END
    go run ./cmd/buildkite-twin -seed-file pipelines.jsonl

Ask for a build, and see how it ended. This twin runs on the real time, so its two jobs take a second each:

    curl -s -H 'Authorization: Bearer ada-token' localhost:8081/v2/organizations/initech/pipelines/web/builds -d '{"commit":"HEAD","branch":"main","message":"Try it"}'
    sleep 4
    curl -s -H 'Authorization: Bearer ada-token' localhost:8081/v2/organizations/initech/pipelines/web/builds/1

Builds of the past are events too, `build_created`, `job_accepted`, `job_started` and `job_finished`: [the example world](buildkite.md#the-example-world) has a month of them, for reports. A build that is still open 30 days after it was made is ended by the twin, as by Buildkite. On the real time that is every old one, so a test that needs one says `-clock step`.

## For the npm twin

An organisation, and a token for CI. A package has a tarball, so have npm publish it rather than write it:

    cat > packages.jsonl <<'END'
    {"at":"2026-01-05T09:00:00Z","actor":"ada","type":"user_created","payload":{"name":"ada","email":"ada@initech.test"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada","type":"org_created","payload":{"name":"initech"}}
    {"at":"2026-01-05T09:00:00Z","actor":"ada","type":"token_issued","payload":{"token":"ci-token","user":"ada","kind":"granular","name":"CI","scopes":["@initech"],"packages_and_scopes_permission":"read-write","bypass_2fa":true}}
    END
    go run ./cmd/npm-twin -seed-file packages.jsonl

In another terminal, in the same directory:

    mkdir hello
    printf '%s\n' registry=http://localhost:8084/ //localhost:8084/:_authToken=ci-token fetch-retries=0 > hello/.npmrc
    echo '{"name":"@initech/hello","version":"1.0.0"}' > hello/package.json
    (cd hello && npm publish --access=public)

Say how often it was downloaded in its first days, move the clock past them, and ask:

    curl -s localhost:8084/_twin/events -d '{"actor":"twin","type":"downloads_counted","payload":{"package":"@initech/hello","from":"2026-01-06","days":[120,95,140],"versions":"1.0.0"}}'
    curl -s localhost:8084/_twin/clock -d '{"advance":"96h"}'
    curl -s localhost:8085/downloads/range/2026-01-06:2026-01-08/@initech/hello

A granular token ends, as npm's do: with no `expires_at`, 7 days after it was made, or 30 for one that only reads. [Who there is](npm.md#who-there-is) has the rest.

## Time

- **`github-twin` and `npm-twin` start at the seed's last event**, or where [a saved log](server.md#a-saved-log) says its clock was, and each write moves the clock by a second. A read moves nothing. What takes time (a job, a day's downloads, a merge queue's wait) comes when you move the clock: `POST /_twin/clock` with `{"advance":"2m"}` or `{"set":"2026-02-01T00:00:00Z"}`. The same seed and requests give the same answers and IDs.
- **`buildkite-twin` runs on the real time**, as its rate limits are of a minute. `-clock step` makes it as the others.
- **Any of them takes `-clock step`, `manual` or `wall`**, the last being the real time ([the flags](server.md#running-it)).
- **What is still to come**: a line after the clock's time is kept, and happens when the clock gets there. Start before the seed's end, `-clock-start 2026-01-06T00:00:00Z`, or send an event with a later `at` to `/_twin/events`.

## When a line is wrong

The twin doesn't start, and names the line and why:

```text
github-twin: start the twin: seed: line 4: event 4 (repo_created): owner of the repository: unknown reference: organisation "initech"
```

- An unknown `type`, or a member that the payload doesn't have, is refused, so a slip of the pen isn't lost in silence.
- What the service itself would refuse is refused too: a push by somebody who can't write, a merge that branch protection holds.
- `POST /_twin/events` takes the same lines into a twin that runs, several at once, all or none, and answers a 400 or a 422 with the same words.

A world of thousands of events is better told by a program, which is a loop that prints such lines. This repository's own is in Go and [not yet for others to import](base-world.md).
