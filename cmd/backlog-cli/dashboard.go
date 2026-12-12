package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"text/tabwriter"

	backlog "github.com/takuji/backlog-api-client-go"
)

func (a authSession) dashboard(ctx context.Context, host string, flags map[string][]string) error {
	noBrowser := flags["no-browser"] != nil
	if noBrowser || flags["web"] != nil {
		origin, err := a.webOrigin(host)
		if err != nil {
			return err
		}
		return a.showWebPage(ctx, origin+"/dashboard", noBrowser)
	}
	client, err := a.client(ctx, host)
	if err != nil {
		return err
	}
	requests := []struct {
		name, path string
		params     backlog.Params
	}{
		{name: "myself", path: "users/myself"},
		{name: "notifications", path: "notifications/count", params: backlog.Params{
			"alreadyRead": false, "resourceAlreadyRead": false,
		}},
		{name: "issues", path: "issues", params: backlog.Params{
			"assigneeId": []int{-1}, "statusId": []int{1, 2, 3},
			"count": 20, "sort": "dueDate", "order": "asc",
		}},
		{name: "projects", path: "projects", params: backlog.Params{"all": false}},
	}
	results := make([]json.RawMessage, len(requests))
	failures := make([]error, len(requests))
	var group sync.WaitGroup
	for i, call := range requests {
		group.Go(func() {
			results[i], failures[i] = request(ctx, client, http.MethodGet, call.path, call.params, false)
		})
	}
	group.Wait()

	summary := make(map[string]json.RawMessage, len(requests))
	for i, call := range requests {
		if failures[i] != nil {
			return fmt.Errorf("dashboard %s: %w", call.name, failures[i])
		}
		summary[call.name] = results[i]
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	if flags["json"] != nil {
		return output(a.out, data, last(flags["json"]))
	}
	return printDashboard(a.out, strings.TrimPrefix(client.WebAppBaseURL(), "https://"), data)
}

func printDashboard(out io.Writer, host string, data json.RawMessage) error {
	type named struct{ Name string }
	var summary struct {
		Myself        named
		Notifications struct{ Count int }
		Issues        []struct {
			IssueKey, Summary, DueDate string
			Status, Priority           named
		}
		Projects []struct{ ProjectKey, Name string }
	}
	if err := json.Unmarshal(data, &summary); err != nil {
		return err
	}
	var result strings.Builder
	fmt.Fprintf(&result, "%s (%s)\n", summary.Myself.Name, host)
	if summary.Notifications.Count > 0 {
		fmt.Fprintf(&result, "Unread notifications: %d\n", summary.Notifications.Count)
	}
	fmt.Fprintln(&result, "\nAssigned Issues:")
	if len(summary.Issues) == 0 {
		fmt.Fprintln(&result, "  No assigned issues.")
	} else {
		table := tabwriter.NewWriter(&result, 0, 4, 2, ' ', 0)
		fmt.Fprintln(table, "  KEY\tSUMMARY\tSTATUS\tPRIORITY\tDUE DATE")
		for _, issue := range summary.Issues {
			date, _, _ := strings.Cut(issue.DueDate, "T")
			fmt.Fprintf(table, "  %s\t%s\t%s\t%s\t%s\n", issue.IssueKey, issue.Summary, issue.Status.Name, issue.Priority.Name, date)
		}
		table.Flush()
	}
	if len(summary.Projects) > 0 {
		fmt.Fprintln(&result, "\nProjects:")
		for _, project := range summary.Projects {
			fmt.Fprintf(&result, "  %-20s %s\n", project.ProjectKey, project.Name)
		}
	}
	_, err := io.WriteString(out, result.String())
	return err
}
