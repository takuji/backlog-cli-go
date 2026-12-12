package main

import (
	"context"
	"io"

	"github.com/urfave/cli/v3"
)

func configureCompletion(cmd *cli.Command) {
	cmd.Hidden = false
	cmd.Command("bash").Action = func(_ context.Context, cmd *cli.Command) error {
		_, err := io.WriteString(cmd.Root().Writer, bashCompletion)
		return err
	}
}

// Forward each word as a distinct argument, including quoted file paths.
// This also works with the Bash version shipped on macOS.
const bashCompletion = `_backlog_cli_complete() {
    local current="${COMP_WORDS[COMP_CWORD]}" line candidate
    local -a args=("${COMP_WORDS[@]:1:COMP_CWORD-1}")
    if [[ "$current" == -* ]]; then
        args+=("$current")
    fi
    COMPREPLY=()
    while IFS= read -r line; do
        candidate="${line%%:*}"
        if [[ -n "$candidate" && "$candidate" == "$current"* ]]; then
            COMPREPLY+=("$candidate")
        fi
    done < <("${COMP_WORDS[0]}" "${args[@]}" --generate-shell-completion 2>/dev/null)
}
complete -o bashdefault -o default -F _backlog_cli_complete backlog-cli
`
