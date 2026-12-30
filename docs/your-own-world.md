# A world of your own

> How to give a twin the people, repositories, pipelines or packages that your test needs: a script asks for them, and a snapshot brings them back before each test.

Two kinds of request set a world up, from any language:

- **The service's own API**, for all that it can do: a repository, a pull request, a build, a publish.
- **`/__control`**, for what people do on the service's pages, what the service does itself, and the harness's rules: users and their tokens, organisations, Apps, a push with no git, how jobs end. [GitHub's](server.md#setting-a-world-up), [Buildkite's](buildkite.md#setting-a-world-up) and [npm's](npm.md#setting-a-world-up) have the whole list.

What the service itself would refuse, such as a merge that branch protection holds, is refused with the reason. A token is any word: `ada-token`. Use nothing real.

**Set up once, start each test from there.** `GET /__control/snapshot` is the whole world as a file, and a `PUT` of it puts the twin back in milliseconds ([snapshots](server.md#snapshots)). [`examples/review-bot`](../examples/review-bot/bot.test.ts) does so: a review bot's tests in TypeScript, with nothing installed but Node.

Or start with [the example world](base-world.md): `--example-world`, in each twin.

The commands below run from the root of this repository, as written. With a [released binary](https://github.com/jay-aye-see-kay/digital-twins/releases), say `github-twin` for `go run ./cmd/github-twin`.

## For the GitHub twin

    go run ./cmd/github-twin

An organisation with one repository, whose workflow runs its tests, a branch with a change, and a pull request. In another terminal:

    put() { curl -sSf -X PUT "localhost:8080/__control/$1" -d "$2"; }
    push() { curl -sSf localhost:8080/__control/repos/initech/web/push -d "$1"; }
    api() { curl -sSf -H "Authorization: Bearer $1" "localhost:8080/$2" "${@:3}"; }
    put users/ada '{"tokens":{"ada-token":{"scopes":["repo","admin:org"]}}}'
    put users/ben '{"tokens":{"ben-token":{"scopes":["repo"]}}}'
    put orgs/initech '{"owner":"ada"}'
    api ada-token orgs/initech/repos -d '{"name":"web","auto_init":true}'
    api ada-token repos/initech/web/collaborators/ben -X PUT -d '{"permission":"push"}'
    api ben-token user/repository_invitations/$(api ben-token user/repository_invitations | jq '.[0].id') -X PATCH
    push '{"as":"ada","branch":"main","commits":[{"message":"Add CI","files":{".github/workflows/ci.yml":"name: CI\non: pull_request\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n"}}]}'
    push '{"as":"ben","branch":"hello","from":"main","commits":[{"message":"Say hello","files":{"hello.txt":"Hello\n"}}]}'
    curl -s localhost:8080/__control/runners -d '{"run_for":60,"outcome":{"conclusion":"success","log":"ok\n"}}'
    api ben-token repos/initech/web/pulls -d '{"title":"Say hello","head":"hello","base":"main"}'

Let its tests run, and approve and merge it:

    curl -s localhost:8080/__control/clock -d '{"advance":"2m"}'
    api ada-token repos/initech/web/commits/hello/check-runs
    api ada-token repos/initech/web/pulls/1/reviews -d '{"event":"APPROVE"}'
    api ada-token repos/initech/web/pulls/1/merge -X PUT -d '{}'
    api ada-token repos/initech/web/pulls/1

## For the Buildkite twin

    go run ./cmd/buildkite-twin

A user, a token, a queue and a pipeline, with a rule that every job passes. In another terminal:

    put() { curl -sSf -X PUT "localhost:8081/__control/$1" -d "$2"; }
    api() { curl -sSf -H 'Authorization: Bearer ada-token' "localhost:8081/v2/organizations/initech/$1" "${@:2}"; }
    put users/ada@initech.test '{"name":"Ada"}'
    put orgs/initech '{"owner":"ada@initech.test","name":"Initech","clusters":{"Default cluster":{"default_queue":"default"}}}'
    put users/ada@initech.test '{"tokens":{"ada-token":{"organization":"initech","description":"A test","scopes":["read_clusters","read_pipelines","write_pipelines","read_builds","write_builds"]}}}'
    api pipelines -d '{"name":"Web","cluster_id":'$(api clusters | jq '.[0].id')',"repository":"git@github.com:initech/web.git","configuration":"steps:\n  - {label: Tests, command: make test}\n  - wait\n  - {label: Package, command: make package}\n"}'
    curl -s localhost:8081/__control/runners -d '{"run_for":1,"outcome":{"exit_status":0,"log":"ok\n"}}'

Ask for a build, and see how it ended. This twin runs on the real time, so its two jobs take a second each:

    api pipelines/web/builds -d '{"commit":"HEAD","branch":"main","message":"Try it"}'
    sleep 4
    api pipelines/web/builds/1

[A month of builds](buildkite.md#setting-a-world-up), for a report, is a loop that asks for one and moves the clock.

## For the npm twin

    go run ./cmd/npm-twin

An organisation, a token for CI, and a package, which npm publishes from a directory of its own. In another terminal:

    put() { curl -sSf -X PUT "localhost:8084/__control/$1" -d "$2"; }
    put users/ada '{"email":"ada@initech.test"}'
    put orgs/initech '{"owner":"ada"}'
    put users/ada '{"tokens":{"ci-token":{"name":"CI","scopes":["@initech"],"packages_and_scopes_permission":"read-write","bypass_2fa":true}}}'
    cd "$(mktemp -d)"
    printf '%s\n' registry=http://localhost:8084/ //localhost:8084/:_authToken=ci-token fetch-retries=0 > .npmrc
    echo '{"name":"@initech/hello","version":"1.0.0"}' > package.json
    npm publish --access=public

Say how often it was downloaded in its first days, move the clock past them, and ask:

    curl -s localhost:8084/__control/downloads -d '{"package":"@initech/hello","from":"2026-01-01","days":[120,95,140],"versions":"1.0.0"}'
    curl -s localhost:8084/__control/clock -d '{"advance":"96h"}'
    curl -s localhost:8085/downloads/range/2026-01-01:2026-01-03/@initech/hello

## Time

- **`github-twin` and `npm-twin` start on 1 January 2026**, or at the end of their example world, and each write moves the clock by a second. A read moves nothing, but a download is a write, as it is counted. What takes time (a job, a day's downloads, a merge queue's wait) comes when you move the clock: `POST /__control/clock` with `{"advance":"2m"}` or `{"set":"2026-02-01T00:00:00Z"}`. The same requests give the same answers and IDs.
- **`buildkite-twin`'s clock runs**, at the machine's time, as its rate limits are of a minute. `--clock-run=false` makes it as the others.
- **Any of them can be let run**: `--clock-run` does so from the start, at the machine's time unless `--clock-start` says another, and `{"run":true}` to `/__control/clock` later, from wherever a history left it ([the clock](server.md#the-clock)).
- **Nothing is dated ahead**, nor back: a history is told from its beginning. Start the clock there (`--clock-start`), and move it on between one thing and the next.
