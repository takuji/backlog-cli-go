# backlog-cli CLI

## Install with Homebrew

```sh
brew install takuji/tap/backlog-cli
```

## Build from source

Build and install the Go port from this checkout.

```sh
go install ./cmd/backlog-cli
```

## Authenticate

```sh
backlog-cli auth login --space your-space.backlog.jp
backlog-cli auth status
```

`auth login` prompts for an API key. Use `--with-token` to read the key from standard
input. For CI, set `BACKLOG_SPACE` and `BACKLOG_API_KEY` to use the API without a saved login.

For OAuth, register `http://localhost:5033/callback` as the redirect URI in Backlog,
set `BACKLOG_OAUTH_CLIENT_ID` and `BACKLOG_OAUTH_CLIENT_SECRET`, then run
`backlog-cli auth login --method oauth --space your-space.backlog.jp`. Set
`BACKLOG_OAUTH_PORT` and update the registered URI if you need a different port.
OAuth access tokens refresh automatically near expiry. Use `auth refresh` to
refresh manually.

Use `auth switch --space HOST` to change the default space, `auth logout --space HOST`
to remove its saved credentials, or `auth token --space HOST` to print its credential
to standard output. Credentials are stored in `backlog-cli/auth.json` under
`XDG_CONFIG_HOME` when set, or the operating system's user configuration directory.

## Usage

```sh
backlog-cli project list
backlog-cli issue list -p PROJECT --status 1 --json issueKey,summary
backlog-cli issue view PROJECT-123 --comments
backlog-cli api users/myself
```

Run `backlog-cli --help` for the available commands and `backlog-cli issue list --help` for
command options. `--space` overrides `BACKLOG_SPACE`. Commands that accept
a project or repository option can also use `BACKLOG_PROJECT` or
`BACKLOG_REPO`, respectively.

## Browser, dashboard, and shell completion

```sh
backlog-cli browse PROJECT-123 --no-browser
backlog-cli browse -p PROJECT --board
backlog-cli dashboard
backlog-cli dashboard --json
backlog-cli dashboard --web
```

Inside a Backlog Git repository, `browse` also accepts an issue number, a file
path with an optional line number, or a directory path ending in `/`.
Use `backlog-cli completion bash`, `backlog-cli completion zsh`, or
`backlog-cli completion fish` to generate a script to source in your shell.

## Direct API access

API commands write JSON by default. Use `backlog-cli api`
to call other Backlog API v2 endpoints. For example, this PATCH reads the
description from a file.

```sh
backlog-cli api issues/PROJECT-123 --method PATCH --field description=@description.md
```
