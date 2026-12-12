package main

import (
	"bufio"
	"io"
	"strconv"
	"strings"
)

func prepareCategory(command string, flags map[string][]string, args []string, env func(string) string, in io.Reader, out io.Writer) (bool, error) {
	if len(args) != 0 {
		id, err := positiveID(args[0], "category ID")
		if err != nil {
			return false, err
		}
		args[0] = strconv.FormatInt(id, 10)
	}

	interactive := terminalInput(in)
	input := bufio.NewReader(in)
	project := last(flags["project"])
	if flags["project"] == nil {
		project = env("BACKLOG_PROJECT")
	}
	if project == "" {
		var err error
		project, err = readRequiredField("Project key or ID", "project", flags["project"] == nil && interactive, input, out)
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
			name, err = readRequiredField("Category name", "name", flags["name"] == nil && interactive, input, out)
			if err != nil {
				return false, err
			}
			flags["name"] = []string{name}
		}
	case "category delete":
		if flags["yes"] != nil {
			return true, nil
		}
		return confirmDeletion("category "+args[0]+" from "+project, interactive, input, out)
	}
	return true, nil
}
