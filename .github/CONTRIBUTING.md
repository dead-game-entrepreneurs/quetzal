# Contributing

Submit changes through a pull request targeting `main`. The GitHub Actions `go`
and `audit-and-image` checks must pass against the latest base branch before
merging. Run the same checks locally with the commands in the
[README](../README.md#development); format Go code with `scripts/go fmt ./...`.
Contributor changes require the repository owner's approval (`CODEOWNERS`); new
commits dismiss previous approvals. CodeRabbit reviews every pull request.
Resolve review conversations, including CodeRabbit's, before merging.

External contributors' workflow runs need maintainer approval before they start.
A workflow approval allows CI to run; it does not approve or merge the code.

The owner also uses pull requests. GitHub does not allow self-approval, so the
owner may explicitly bypass the review requirement for their own pull requests.
The separate CI and pull request requirements still apply. Force pushes and
branch deletion are blocked on the default branch.

A merge to `main` deploys to production once CI passes
([automatic deployment](../docs/deployment.md#automatic-deployment)) and
restarts the server, so merge when a restart is acceptable. Changes to a game's
wire behavior or connectivity need the client evidence described in
[AGENTS.md](../AGENTS.md#work-from-client-evidence).

Keep runtime configuration, credentials, game binaries, captures, and player data
out of commits. Use the private reporting process in [SECURITY.md](SECURITY.md) for
vulnerabilities. Dependabot changes require review and are not merged automatically.
