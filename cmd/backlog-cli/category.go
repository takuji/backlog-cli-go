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

func prepareCategory(command string, flags map[string][]string, args []string, env func(string) string, in io.Reader, out io.Writer) (bool, error) {
	if len(args) != 0 {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			return false, fmt.Errorf("category ID must be a positive integer: %q", args[0])
		}
		args[0] = strconv.FormatInt(id, 10)
	}

	file, isFile := in.(*os.File)
	interactive := isFile && term.IsTerminal(int(file.Fd()))
	input := bufio.NewReader(in)
	project := last(flags["project"])
	if flags["project"] == nil {
		project = env("BACKLOG_PROJECT")
	}
	if project == "" {
		var err error
		project, err = readCategoryField("Project key or ID", "project", flags["project"] == nil && interactive, input, out)
		if err != nil {
			return false, err
		}
	}
	flags["project"] = []string{project}

	switch command {
	case "category create", "category edit":
		name := last(flags["name"])
		if strings.TrimSpace(name) == "" {
			var err error
			name, err = readCategoryField("Category name", "name", flags["name"] == nil && interactive, input, out)
			if err != nil {
				return false, err
			}
			flags["name"] = []string{name}
		}
	case "category delete":
		if flags["yes"] != nil {
			return true, nil
		}
		if !interactive {
			return false, errors.New("confirmation required: use --yes in non-interactive mode")
		}
		if _, err := fmt.Fprintf(out, "Delete category %s from %s? This cannot be undone. [y/N] ", args[0], project); err != nil {
			return false, err
		}
		answer, err := input.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "y", "yes":
		default:
			_, err := fmt.Fprintln(out, "Cancelled.")
			return false, err
		}
	}
	return true, nil
}

func readCategoryField(label, flag string, interactive bool, input *bufio.Reader, out io.Writer) (string, error) {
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
	return "", fmt.Errorf("--%s is required", flag)
}
