---
name: backlog-cli
description: Use the backlog-cli command to read or update Nulab Backlog issues, projects, pull requests, documents, wiki pages, and notifications. Activate when the user asks to work with data in a Backlog space using the CLI.
---

# Backlog CLI

Use `backlog-cli <group> <command> --help` to check the installed version's flags before composing a command. Prefer dedicated commands. If the executable is missing, the Homebrew package is `takuji/tap/backlog-cli`. From a source checkout, `go build -o bin/backlog-cli ./cmd/backlog-cli` builds a local executable.

## Space and authentication

- Use the requested space hostname with `--space` when the task names a space. Otherwise the CLI uses `BACKLOG_SPACE` or the saved default. Project and repository options can also fall back to `BACKLOG_PROJECT` and `BACKLOG_REPO`. Pass `-p` or `-R` explicitly when the user identifies those targets.
- Reuse an existing login or credentials supplied through the environment. Verify the identity for the intended space with `backlog-cli user me` when needed. `auth status` reports saved logins. Environment-only auth can work even when it reports no saved credentials.
- When an API key is present in `BACKLOG_API_KEY`, the CLI uses it with the selected hostname. If that key belongs to another space, use the intended space's credential source before making a request. Keep credentials out of command arguments, logs, and replies. If login is required, ask the user to configure it in their terminal or inject the environment variables securely.

## Read and update

- Most commands return JSON by default. Use `--json=field1,field2` for top-level field selection on objects or list entries. Use bare `--json` for the dashboard and status summaries when parsing their output. Use `browse --no-browser` to obtain a URL. Inside a Backlog Git checkout, `browse` uses the space inferred from the remote, so check the URL's hostname when targeting a different space.
- Scope issue searches to the requested project. For example, `backlog-cli issue list -p PROJECT --assignee @me --count 50 --json=issueKey,summary,status`. When asked for all matches, follow the command's pagination flags. For `issue list`, advance `--offset` by the number of results received until a page is empty. Use `issue count` for totals.
- Inspect the target before changing it when its identity or current state matters. Use `issue view PROJECT-123 --comments` to include comments and `issue-type list -p PROJECT` to resolve a type to its ID before creating an issue. `issue create` requires project, title, type, and priority. Supply required fields explicitly in noninteractive sessions.
- Apply only the requested changes. For delete commands that prompt, pass `--yes` only after the user has authorized deletion of the specific target. If a create, comment, or other non-idempotent request times out, look for the result before retrying.

## Direct API fallback

Use `backlog-cli api <relative-endpoint>` for an operation the dedicated commands do not expose. It uses GET by default. Set the method explicitly for mutations and send form parameters as `--field 'key=value'`. Use `--field 'key=@path'` or `--field 'key=@-'` to read a value from a file or standard input. Use `--raw-field` when a value starting with `@` is literal. For array form parameters, use `--field 'key[]=value'` for each value.
