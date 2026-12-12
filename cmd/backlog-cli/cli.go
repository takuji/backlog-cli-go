package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"
)

func run(ctx context.Context, args []string, env func(string) string, in io.Reader, out io.Writer, httpClient *http.Client) error {
	root := &cli.Command{
		Name:                            "backlog-cli",
		EnableShellCompletion:           true,
		ConfigureShellCompletionCommand: configureCompletion,
		Usage:                           "Backlog command-line client",
		Description:                     "Run backlog-cli auth login or set BACKLOG_SPACE and BACKLOG_API_KEY to authenticate.",
		Reader:                          in,
		Writer:                          out,
		Action:                          showHelpOrUnknownCommand,
		OnUsageError:                    returnUsageError,
	}
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		spec := commands[name]
		groupName, subName, grouped := strings.Cut(name, " ")
		parent := root
		if grouped {
			parent = root.Command(groupName)
			if parent == nil {
				parent = &cli.Command{Name: groupName, Action: showHelpOrUnknownCommand, OnUsageError: returnUsageError}
				root.Commands = append(root.Commands, parent)
			}
		} else {
			subName = groupName
		}

		opts := optionsFor(name, spec)
		leaf := &cli.Command{
			Name:                      subName,
			ArgsUsage:                 argsUsage(spec),
			Flags:                     cliFlags(opts),
			HideHelpCommand:           true,
			DisableSliceFlagSeparator: true,
			OnUsageError:              returnUsageError,
			Action: func(ctx context.Context, cmd *cli.Command) error {
				flags := make(map[string][]string)
				for key, opt := range opts {
					if opt.kind == toggle {
						if cmd.Bool(key) {
							flags[key] = []string{"true"}
						}
					} else if cmd.IsSet(key) {
						flags[key] = cmd.StringSlice(key)
					}
				}
				return execute(ctx, name, spec, opts, flags, cmd.Args().Slice(), env, in, out, httpClient)
			},
		}
		parent.Commands = append(parent.Commands, leaf)
	}
	return root.Run(ctx, append([]string{root.Name}, normalizeJSON(root, args)...))
}

func cliFlags(opts map[string]option) []cli.Flag {
	names := make([]string, 0, len(opts))
	for name := range opts {
		names = append(names, name)
	}
	slices.Sort(names)
	flags := make([]cli.Flag, 0, len(opts))
	for _, name := range names {
		var short []string
		for alias, canonical := range aliases {
			if canonical == name {
				short = append(short, alias)
			}
		}
		switch name {
		case "branch":
			short = append(short, "b")
		case "commit":
			short = append(short, "c")
		case "name":
			short = append(short, "n")
		case "key":
			short = append(short, "k")
		case "directory":
			short = append(short, "d")
		}
		slices.Sort(short)

		if opts[name].kind == toggle {
			flags = append(flags, &cli.BoolFlag{Name: name, Aliases: short})
		} else {
			flag := &cli.StringSliceFlag{Name: name, Aliases: short}
			if name == "json" {
				flag.Usage = "Select JSON fields (comma-separated, optional)"
			}
			flags = append(flags, flag)
		}
	}
	return flags
}

// normalizeJSON inserts an empty value for the legacy bare --json option.
// urfave/cli parses the resulting flags and positional arguments.
func normalizeJSON(root *cli.Command, args []string) []string {
	cmd := root
	i := 0
	for i < len(args) {
		sub := cmd.Command(args[i])
		if sub == nil {
			break
		}
		cmd = sub
		i++
	}
	if !slices.ContainsFunc(cmd.Flags, func(flag cli.Flag) bool {
		return slices.Contains(flag.Names(), "json")
	}) {
		return args
	}
	copied := false
	for ; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "--json" && (i+1 == len(args) || strings.HasPrefix(args[i+1], "-")) {
			if !copied {
				args = slices.Clone(args)
				copied = true
			}
			args[i] = "--json="
			continue
		}
		if !strings.HasPrefix(arg, "-") || strings.Contains(arg, "=") {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-")
		for _, flag := range cmd.Flags {
			if slices.Contains(flag.Names(), name) {
				if doc, ok := flag.(cli.DocGenerationFlag); ok && doc.TakesValue() {
					i++
				}
				break
			}
		}
	}
	return args
}

func showHelpOrUnknownCommand(_ context.Context, cmd *cli.Command) error {
	if cmd.NArg() > 0 {
		name := cmd.Args().First()
		if cmd != cmd.Root() {
			name = cmd.Name + " " + name
		}
		return fmt.Errorf("unknown command %q. See backlog-cli --help", name)
	}
	if cmd == cmd.Root() {
		return cli.ShowRootCommandHelp(cmd)
	}
	return cli.ShowSubcommandHelp(cmd)
}

func returnUsageError(_ context.Context, _ *cli.Command, err error, _ bool) error {
	return err
}
