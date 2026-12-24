# Ordering forks by stars and watchers over REST

Needs test org: record first.

`GET /repos/{o}/{r}/forks?sort=stargazers` and `sort=watchers` answer 501 (`ReposListForks` in `internal/github/rest/service_repo.go`). GraphQL's `STARGAZERS` order is served (card 270), so each is a sort `orgproj.RepoQuery` nearly has. Not settled by the description, which says only "`stargazers` will sort by star count": which way it sorts, and whether `watchers` counts stars (as `watchers_count` does) or subscribers. A capture of a repository with two forks, one starred and the other watched, settles both.
