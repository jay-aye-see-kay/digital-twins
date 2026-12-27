# Actions fetched from the twin

`github-runner` refuses every `uses:` but `actions/checkout`, for which it has [its own checkout](../../docs/actions-runner.md#uses). GitHub's runner fetches an action from the server: `owner/repo[/path]@ref` as a tarball of that repository (`GET /repos/{owner}/{repo}/tarball/{ref}`, documented), `./path` from the workspace.

- `./path` and a repository of the twin's: read `action.yml`, and run `composite` (its `run:` steps with `inputs`, `outputs` and `github.action_path`) as a job's steps are run.
- `node20` and `node24` with `node` on the machine: `INPUT_*`, `main`, `pre` and `post`, `GITHUB_STATE`. Then a world with a mirror of `softprops/action-gh-release` or of `actions/checkout` runs the real one, and the stand-in for checkout is only for a world without.
- A story or a script that mirrors an action into a twin (`git clone --mirror`, `git push`), as a world's setup.
- `docker` actions stay refused by name.
