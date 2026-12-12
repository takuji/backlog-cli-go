package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"
)

type groupInput struct {
	required   string
	numeric    string
	integerArg bool
	confirm    string
}

var groupCommandInputs = map[string]groupInput{
	"document attachments": {},
	"document create":      {required: "project title"},
	"document delete":      {confirm: "document"},
	"document edit":        {},
	"issue close":          {numeric: "notify"},
	"issue delete":         {confirm: "issue"},
	"issue reopen":         {numeric: "notify"},
	"issue status":         {},
	"issue-type create":    {required: "project color name"},
	"issue-type delete":    {required: "project substitute-issue-type-id", numeric: "substitute-issue-type-id", integerArg: true, confirm: "issue type"},
	"issue-type edit":      {required: "project", integerArg: true},
	"milestone create":     {required: "project name"},
	"milestone delete":     {required: "project", integerArg: true, confirm: "milestone"},
	"milestone edit":       {required: "project", integerArg: true},
	"pr comment":           {required: "project repo", numeric: "notify", integerArg: true},
	"pr create":            {required: "project repo base head title body", numeric: "notify attachment"},
	"pr edit":              {required: "project repo", numeric: "notify", integerArg: true},
	"pr status":            {required: "project repo"},
	"project add-user":     {required: "project user-id", numeric: "user-id"},
	"project create":       {required: "key name"},
	"project delete":       {required: "project", confirm: "project"},
	"project edit":         {required: "project"},
	"project remove-user":  {required: "project user-id", numeric: "user-id"},
	"repo clone":           {required: "project"},
	"star add":             {numeric: "comment wiki pr-comment"},
	"star remove":          {integerArg: true},
	"status create":        {required: "project color name"},
	"status delete":        {required: "project substitute-status-id", numeric: "substitute-status-id", integerArg: true, confirm: "status"},
	"status edit":          {required: "project", integerArg: true},
	"watching add":         {required: "issue"},
	"watching delete":      {integerArg: true, confirm: "watching"},
	"wiki create":          {required: "project name"},
	"wiki delete":          {integerArg: true, confirm: "wiki page"},
	"wiki edit":            {integerArg: true},
}

func terminalInput(in io.Reader) bool {
	file, ok := in.(*os.File)
	return ok && term.IsTerminal(int(file.Fd()))
}

func prepareGroupInputs(rules groupInput, flags map[string][]string, args []string, env func(string) string, in io.Reader, out io.Writer) (bool, error) {
	if rules.integerArg {
		id, err := positiveID(args[0], "ID")
		if err != nil {
			return false, err
		}
		args[0] = strconv.FormatInt(id, 10)
	}
	interactive := terminalInput(in)
	input := bufio.NewReader(in)
	for _, name := range strings.Fields(rules.required) {
		value := last(flags[name])
		if flags[name] == nil && (name == "project" || name == "repo") {
			value = env("BACKLOG_" + strings.ToUpper(name))
		}
		if strings.TrimSpace(value) == "" {
			var err error
			prompt := interactive && flags[name] == nil
			switch name {
			case "color", "substitute-status-id", "substitute-issue-type-id", "issue":
				prompt = false
			}
			value, err = readRequiredField(strings.ReplaceAll(name, "-", " "), name, prompt, input, out)
			if err != nil {
				return false, err
			}
		}
		flags[name] = []string{value}
	}
	for _, name := range strings.Fields(rules.numeric) {
		var ids []string
		for _, value := range flags[name] {
			for entry := range strings.SplitSeq(value, ",") {
				id, err := positiveID(strings.TrimSpace(entry), "--"+name)
				if err != nil {
					return false, err
				}
				ids = append(ids, strconv.FormatInt(id, 10))
			}
		}
		if len(ids) > 0 {
			flags[name] = ids
		}
	}
	if rules.confirm == "" || flags["yes"] != nil {
		return true, nil
	}
	target := last(args)
	if target == "" {
		target = last(flags["project"])
	}
	if project := last(flags["project"]); project != "" && rules.confirm != "project" {
		target += " from " + project
	}
	return confirmDeletion(rules.confirm+" "+target, interactive, input, out)
}

func positiveID(value, label string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer: %q", label, value)
	}
	return id, nil
}

func readRequiredField(label, name string, interactive bool, input *bufio.Reader, out io.Writer) (string, error) {
	if interactive {
		if _, err := fmt.Fprintf(out, "%s: ", label); err != nil {
			return "", err
		}
		line, err := input.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if value := strings.TrimSpace(line); value != "" {
			return value, nil
		}
	}
	return "", fmt.Errorf("--%s is required", name)
}

func confirmDeletion(target string, interactive bool, input *bufio.Reader, out io.Writer) (bool, error) {
	if !interactive {
		return false, errors.New("confirmation required: use --yes in non-interactive mode")
	}
	if _, err := fmt.Fprintf(out, "Delete %s? This cannot be undone. [y/N] ", target); err != nil {
		return false, err
	}
	answer, err := input.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	default:
		_, err := fmt.Fprintln(out, "Cancelled.")
		return false, err
	}
}
