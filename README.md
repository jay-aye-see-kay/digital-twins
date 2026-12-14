# digital-twins

> Digital twins of the services dev-tooling pipelines read, starting with GitHub: deterministic, high-fidelity behavioural clones for testing.

Experimental. Start with [AGENTS.md](AGENTS.md) for the goal and architecture rules, and the [initial brief](docs/initial-brief.md) for the original intent.

## Running the GitHub twin

Alpha binaries for linux and macOS are on the [releases page](https://github.com/jay-aye-see-kay/digital-twins/releases) ([releasing](docs/releasing.md)). Or from source:

    go run ./cmd/github-twin -seed-file world.jsonl

It serves GraphQL (`/graphql`) and REST (everything else) on one host like `api.github.com`, and the `/_twin` control plane, on `127.0.0.1:8080`. GraphQL and REST both serve the organisation domain ([docs/graphql-organisation.md](docs/graphql-organisation.md), [docs/rest-organisation.md](docs/rest-organisation.md)); every other GraphQL field and REST operation answers "not implemented". Authentication, the clock and the event log work too:

    curl -s localhost:8080/_twin/status
    curl -s -X POST localhost:8080/_twin/events -d '{"actor":"alice","type":"user_created","payload":{"login":"alice"}}'
    curl -s -X POST localhost:8080/_twin/events -d '{"actor":"alice","type":"token_issued","payload":{"token":"alice-token","login":"alice","scopes":["repo"]}}'
    curl -s -H 'Authorization: Bearer alice-token' localhost:8080/users/alice    # REST: the profile, with URLs back to this twin
    curl -s -H 'Authorization: Bearer alice-token' localhost:8080/graphql \
      -d '{"query":"{ viewer { login } organization(login: \"acme\") { repositories(first: 5) { nodes { name } } } }"}'
    curl -s -X POST localhost:8080/_twin/clock -d '{"advance":"1h"}'
    curl -s localhost:8080/_twin/events                                         # the log, as a seed

It serves `git clone` too, at GitHub's paths, with a token as the password ([docs/git.md](docs/git.md)):

    git clone http://x-access-token:alice-token@localhost:8080/acme/api.git

Flags (each also an environment variable) choose the listen address, the seed file, the clock (`step`, `manual` or `wall`), its start and step, the random seed, and where the served repositories are written. `github-twin -h` lists them, and [docs/server.md](docs/server.md) explains them and the control plane. Point a consumer at it by setting its API base URL (Octokit's `baseUrl`, for example).

## Layout

| Path | What |
| --- | --- |
| `cmd/github-twin/` | The binary: flags, seed file, graceful shutdown |
| `internal/server/` | HTTP routing, the lock around API requests, `/_twin` |
| `internal/twin/` | The twin: log, clock, projection and the one mutex |
| `internal/github/` | The generated GraphQL and REST APIs, git serving, and authentication |
| `internal/eventlog/`, `internal/projection/` | The event log and the SQLite projection, one package per domain (organisations, pull requests) |
| `internal/gitmodel/` | The git the pull request domain needs: commits with real SHAs, merge bases, diffs, merges |
| `internal/gitrepo/` | Writes a repository's commits and refs into a real bare repository for git to serve |
| `internal/story/`, `internal/world/` | The story builder, and the base world it tells |
| `docs/` | Design notes; `initial-brief.md` |
| `tasks/` | Task cards; see [tasks/README.md](tasks/README.md) |

## Developing

The tools come from a Nix flake: `nix develop` (or direnv, `.envrc`), then [mise](https://mise.jdx.dev) runs the tasks ([tools and shipping](docs/tools-and-shipping.md)).

    mise run check    # report-only
    mise run verify   # may auto-fix
