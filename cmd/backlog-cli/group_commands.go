package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"

	backlog "github.com/takuji/backlog-api-client-go"
)

func runGroupCommand(ctx context.Context, name string, client *backlog.Client, method, path string, params backlog.Params, flags map[string][]string, in io.Reader, out io.Writer) error {
	switch name {
	case "issue status", "pr status":
		return showAssignedStatus(ctx, name, client, path, flags, out)
	case "repo clone":
		return cloneRepository(ctx, client, path, flags, in, out)
	case "document edit":
		var err error
		path, params, err = documentUpdate(path, params, flags, in)
		if err != nil {
			return err
		}
	case "document create", "wiki create", "wiki edit":
		if err := setPipedBody(params, flags, in); err != nil {
			return err
		}
		if name == "wiki create" && params["content"] == nil {
			params["content"] = ""
		}
	case "wiki delete":
		params["mailNotify"] = flags["mail-notify"] != nil
	case "issue close":
		resolution, err := closeResolution(last(flags["resolution"]))
		if err != nil {
			return err
		}
		params["statusId"], params["resolutionId"] = 4, resolution
	case "issue reopen":
		params["statusId"] = 1
	case "project create":
		params["chartEnabled"] = flags["chart-enabled"] != nil
		params["subtaskingEnabled"] = flags["subtasking-enabled"] != nil
		if flags["text-formatting-rule"] == nil {
			params["textFormattingRule"] = "markdown"
		}
	case "watching add":
		if flags["note"] == nil {
			params["note"] = ""
		}
	case "star add":
		if len(params) != 1 {
			return errors.New("specify exactly one of --issue, --comment, --wiki, or --pr-comment")
		}
		if err := resolveRelatedIssue(ctx, client, params, flags); err != nil {
			return err
		}
	case "pr create", "pr edit":
		if err := resolveRelatedIssue(ctx, client, params, flags); err != nil {
			return err
		}
		if value := last(flags["assignee"]); value != "" && value != "@me" {
			if _, err := positiveID(value, "--assignee"); err != nil {
				return err
			}
		}
	case "pr comment":
		var err error
		method, path, params, err = preparePRComment(ctx, client, path, params, flags, in)
		if err != nil {
			return err
		}
	}
	data, err := request(ctx, client, method, path, params, false)
	if err != nil {
		return err
	}
	switch name {
	case "document attachments":
		var doc struct{ Attachments json.RawMessage }
		if err := json.Unmarshal(data, &doc); err != nil {
			return err
		}
		data = doc.Attachments
		if len(data) == 0 || string(data) == "null" {
			data = json.RawMessage("[]")
		}
	case "star add", "star remove":
		if len(data) == 0 {
			message := "Star added."
			if name == "star remove" {
				message = "Star removed."
			}
			_, err := fmt.Fprintln(out, message)
			return err
		}
	}
	if len(data) == 0 {
		return nil
	}
	return output(out, data, last(flags["json"]))
}

func closeResolution(value string) (int64, error) {
	switch value {
	case "", "fixed":
		return 0, nil
	case "wont-fix":
		return 1, nil
	case "invalid":
		return 2, nil
	case "duplicate":
		return 3, nil
	case "cannot-reproduce":
		return 4, nil
	}
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 0 {
		return 0, fmt.Errorf("invalid resolution %q", value)
	}
	return id, nil
}

func resolveRelatedIssue(ctx context.Context, client *backlog.Client, params backlog.Params, flags map[string][]string) error {
	if flags["issue"] == nil {
		return nil
	}
	value := last(flags["issue"])
	if value == "" {
		return errors.New("--issue requires an issue ID or key")
	}
	if issueNumberPattern.MatchString(value) {
		id, err := positiveID(value, "--issue")
		if err != nil {
			return err
		}
		params["issueId"] = id
		return nil
	}
	issue, err := client.GetIssue(ctx, value, nil)
	if err != nil {
		return err
	}
	params["issueId"] = issue.ID
	return nil
}

func setPipedBody(params backlog.Params, flags map[string][]string, in io.Reader) error {
	if flags["body"] != nil || terminalInput(in) {
		return nil
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	if len(data) > 0 {
		params["content"] = string(data)
	}
	return nil
}

func documentUpdate(path string, params backlog.Params, flags map[string][]string, in io.Reader) (string, backlog.Params, error) {
	hasBody, hasFile := flags["body"] != nil, flags["body-file"] != nil
	hasMetadata := flags["title"] != nil || flags["emoji"] != nil
	if hasBody && hasFile {
		return "", nil, errors.New("use either --body or --body-file")
	}
	if hasMetadata == (hasBody || hasFile) {
		return "", nil, errors.New("use --title or --emoji for a metadata edit, or --body or --body-file for a body edit")
	}
	if hasMetadata {
		return path, params, nil
	}
	body := last(flags["body"])
	if hasFile {
		filename := last(flags["body-file"])
		var data []byte
		var err error
		if filename == "-" {
			data, err = io.ReadAll(in)
		} else {
			data, err = os.ReadFile(filename)
		}
		if err != nil {
			return "", nil, err
		}
		body = string(data)
	}
	return path + "/content", backlog.Params{"content": body}, nil
}

func cloneRepository(ctx context.Context, client *backlog.Client, path string, flags map[string][]string, in io.Reader, out io.Writer) error {
	data, err := request(ctx, client, http.MethodGet, path, nil, false)
	if err != nil {
		return err
	}
	if flags["json"] != nil {
		return output(out, data, last(flags["json"]))
	}
	var repo struct{ SSHURL, HTTPURL string }
	if err := json.Unmarshal(data, &repo); err != nil {
		return err
	}
	remote := repo.SSHURL
	if flags["http"] != nil {
		remote = repo.HTTPURL
		parsed, err := url.Parse(remote)
		if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
			return errors.New("Backlog did not return a valid HTTP clone URL")
		}
	} else if strings.HasPrefix(remote, "ssh://") {
		parsed, err := url.Parse(remote)
		if err != nil || parsed.Hostname() == "" || parsed.Path == "" {
			return errors.New("Backlog did not return a valid SSH clone URL")
		}
	} else {
		// Backlog spaces can use a custom SSH host.
		userHost, repoPath, ok := strings.Cut(remote, ":")
		if !ok || !strings.Contains(userHost, "@") || strings.ContainsAny(userHost, "/\\") || repoPath == "" || strings.HasPrefix(repoPath, ":") {
			return errors.New("Backlog did not return a valid SSH clone URL")
		}
	}
	args := []string{"-c", "protocol.ext.allow=never", "clone", "--", remote}
	if directory := last(flags["directory"]); directory != "" {
		args = append(args, directory)
	}
	git := exec.CommandContext(ctx, "git", args...)
	git.Stdin, git.Stdout, git.Stderr = in, out, os.Stderr
	if err := git.Run(); err != nil {
		return fmt.Errorf("git clone: %w", err)
	}
	return nil
}
