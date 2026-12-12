package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	backlog "github.com/takuji/backlog-api-client-go"
)

func preparePRComment(ctx context.Context, client *backlog.Client, path string, params backlog.Params, flags map[string][]string, in io.Reader) (string, string, backlog.Params, error) {
	if flags["list"] != nil {
		if flags["edit-last"] != nil || flags["body"] != nil || flags["notify"] != nil {
			return "", "", nil, errors.New("--list cannot be combined with --edit-last, --body, or --notify")
		}
		return http.MethodGet, path, backlog.Params{"order": "asc"}, nil
	}
	if err := setPipedBody(params, flags, in); err != nil {
		return "", "", nil, err
	}
	if body, _ := params["content"].(string); strings.TrimSpace(body) == "" {
		return "", "", nil, errors.New("comment body is required: use --body or pipe input")
	}
	if flags["edit-last"] == nil {
		return http.MethodPost, path, params, nil
	}
	me, err := client.GetMyself(ctx)
	if err != nil {
		return "", "", nil, err
	}
	var maxID int64
	for {
		query := backlog.Params{"order": "desc", "count": 100}
		if maxID > 0 {
			query["maxId"] = maxID
		}
		const pageSize = 100
		data, err := request(ctx, client, http.MethodGet, path, query, false)
		if err != nil {
			return "", "", nil, err
		}
		var comments []struct {
			ID          int64
			CreatedUser struct{ ID int64 }
		}
		if err := json.Unmarshal(data, &comments); err != nil {
			return "", "", nil, err
		}
		var oldest int64
		for _, comment := range comments {
			if comment.ID > 0 && comment.CreatedUser.ID == me.ID {
				return http.MethodPatch, fmt.Sprintf("%s/%d", path, comment.ID), backlog.Params{"content": params["content"]}, nil
			}
			if comment.ID > 0 && (oldest == 0 || comment.ID < oldest) {
				oldest = comment.ID
			}
		}
		if len(comments) < pageSize || oldest <= 1 || (maxID > 0 && oldest > maxID) {
			break
		}
		maxID = oldest - 1
	}
	return "", "", nil, errors.New("no comment by you was found on this pull request")
}

func showAssignedStatus(ctx context.Context, command string, client *backlog.Client, path string, flags map[string][]string, out io.Writer) error {
	user, err := request(ctx, client, http.MethodGet, "users/myself", nil, false)
	if err != nil {
		return err
	}
	var me struct {
		ID   int64
		Name string
	}
	if err := json.Unmarshal(user, &me); err != nil {
		return err
	}
	params := backlog.Params{"assigneeId": []int64{me.ID}, "count": 100}
	key, label := "issues", "Issues"
	if command == "pr status" {
		params["statusId"] = []int{1, 2, 3}
		key, label = "pullRequests", "Pull requests"
	}
	items, err := request(ctx, client, http.MethodGet, path, params, false)
	if err != nil {
		return err
	}
	if flags["json"] != nil {
		data, err := json.Marshal(map[string]json.RawMessage{"user": user, key: items})
		if err != nil {
			return err
		}
		return output(out, data, last(flags["json"]))
	}
	var records []struct {
		IssueKey, Summary string
		Number            int64
		Status            struct{ Name string }
	}
	if err := json.Unmarshal(items, &records); err != nil {
		return err
	}
	if len(records) == 0 {
		_, err := fmt.Fprintf(out, "No %s assigned to you.\n", strings.ToLower(label))
		return err
	}
	var statuses []string
	byStatus := make(map[string][]string)
	for _, record := range records {
		status := record.Status.Name
		if _, ok := byStatus[status]; !ok {
			statuses = append(statuses, status)
		}
		item := record.IssueKey
		if command == "pr status" {
			item = fmt.Sprintf("#%d", record.Number)
		}
		byStatus[status] = append(byStatus[status], item+"  "+record.Summary)
	}
	var result strings.Builder
	fmt.Fprintf(&result, "%s assigned to %s:\n", label, me.Name)
	for _, status := range statuses {
		fmt.Fprintf(&result, "\n  %s (%d):\n", status, len(byStatus[status]))
		for _, item := range byStatus[status] {
			fmt.Fprintf(&result, "    %s\n", item)
		}
	}
	_, err = io.WriteString(out, result.String())
	return err
}
