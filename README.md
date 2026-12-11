# backlog-cli CLI

## Install with Homebrew

You need GitHub access to `takuji/homebrew-tap` and `takuji/backlog-cli-go`,
with SSH authentication configured.

```sh
brew tap takuji/tap git@github.com:takuji/homebrew-tap.git
brew install takuji/tap/backlog-cli
```

## Build from source

Build and install the Go port from this checkout.

```sh
go install ./cmd/backlog-cli
export BACKLOG_SPACE=your-space.backlog.jp
# Set BACKLOG_API_KEY to your Backlog API key.
backlog-cli project list
backlog-cli issue list -p PROJECT --status 1 --json issueKey,summary
backlog-cli issue view PROJECT-123 --comments
backlog-cli api users/myself
```

Run `backlog-cli --help` for the available commands and `backlog-cli issue list --help` for
command options. `--space` overrides `BACKLOG_SPACE`. Commands that accept
a project or repository option can also use `BACKLOG_PROJECT` or
`BACKLOG_REPO`, respectively.

This first Go port uses API-key authentication and writes JSON by default.
OAuth login and credential storage, interactive prompts, browser integration,
shell completion, and some dedicated subcommands are pending. Use `backlog-cli api`
to call other Backlog API v2 endpoints. For example, this PATCH reads the
description from a file.

```sh
backlog-cli api issues/PROJECT-123 --method PATCH --field description=@description.md
```
