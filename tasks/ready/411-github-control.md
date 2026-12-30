# 411: GitHub's people, Apps and pushes by `/__control`

Depends on: 409

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

A script with only an HTTP client can set up any world that the GitHub twin can hold.

## Context

[Setting a world up](../../docs/one-state.md#setting-a-world-up), and [a push without git](../../docs/one-state.md#a-push-without-git). About 215 of GitHub's 252 writes have an API operation already. What hasn't: accounts, organisations' creation and plan, Apps, personal tokens, spam flags, two-factor, package settings, download counts.

## In scope

- `PUT users/{login}`, `orgs/{login}`, `apps/{slug}`, `apps/{slug}/installations/{account}`. An App's answer has its private key (`internal/appkey` makes one from the slug).
- `POST repos/{owner}/{repo}/push`.
- Package access, links and download counts, one endpoint each.
- Go through what no API operation causes, and say of each: an endpoint, or not wanted.

- `control.Routes` are whole paths: `users/{login}` needs patterns, as `http.ServeMux` has them. You make them, for [412](412-buildkite-npm-control.md) too.

## Out of scope

- Anything that one reasonable API call does.

## Done when

- [ ] A test sets up, over HTTP alone, an organisation with two people, an App with a webhook, a repository with a workflow, and a pull request, and the App hears of its review.
