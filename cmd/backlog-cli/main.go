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
	"os/signal"
	"strings"

	backlog "github.com/takuji/backlog-api-client-go"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, nil); err != nil {
		fmt.Fprintln(os.Stderr, "backlog-cli:", err)
		os.Exit(1)
	}
}

type command struct {
	method string
	path   string
	args   []string
	flags  string
}

func get(path string, args ...string) command {
	return command{method: "GET", path: path, args: args}
}

func query(path, flags string, args ...string) command {
	return command{method: "GET", path: path, args: args, flags: flags}
}

const issueFilters = "project-ids=projectId[] assignee=assigneeId[] status=statusId[] priority=priorityId[] keyword created-since=createdSince created-until=createdUntil updated-since=updatedSince updated-until=updatedUntil due-since=dueDateSince due-until=dueDateUntil"
const page = "count offset"
const idPage = "count min-id=minId max-id=maxId order"

const issueFields = "title=summary description type=issueTypeId priority=priorityId assignee=assigneeId category=categoryId[] version=versionId[] milestone=milestoneId[] parent-issue=parentIssueId start-date=startDate due-date=dueDate estimated-hours=estimatedHours actual-hours=actualHours notify=notifiedUserId[] attachment=attachmentId[]"

var commands = map[string]command{
	"browse":                {args: []string{"target?"}, flags: "project branch commit! no-browser! issues! board! gantt! wiki! documents! files! git! svn! settings!"},
	"dashboard":             {flags: "web! no-browser!"},
	"auth login":            {flags: "method with-token!"},
	"auth logout":           {},
	"auth status":           {flags: "show-token!"},
	"auth switch":           {},
	"auth token":            {},
	"auth refresh":          {},
	"api":                   {args: []string{"endpoint"}},
	"project remove-user":   {method: "DELETE", path: "projects/{project}/users", flags: "user-id=userId"},
	"project edit":          {method: "PATCH", path: "projects/{project}", flags: "key name chart-enabled!=chartEnabled subtasking-enabled!=subtaskingEnabled project-leader-can-edit-project-leader!=projectLeaderCanEditProjectLeader text-formatting-rule=textFormattingRule archived!"},
	"project delete":        {method: "DELETE", path: "projects/{project}", flags: "yes!"},
	"project create":        {method: "POST", path: "projects", flags: "key name chart-enabled!=chartEnabled subtasking-enabled!=subtaskingEnabled project-leader-can-edit-project-leader!=projectLeaderCanEditProjectLeader text-formatting-rule=textFormattingRule"},
	"project add-user":      {method: "POST", path: "projects/{project}/users", flags: "user-id=userId"},
	"project list":          query("projects", "archived! all!"),
	"project view":          get("projects/{project}"),
	"project users":         get("projects/{project}/users"),
	"project activities":    query("projects/{project}/activities", idPage+" activity-type=activityTypeId[]"),
	"issue status":          {method: "GET", path: "issues"},
	"issue reopen":          {method: "PATCH", path: "issues/{issue}", args: []string{"issue"}, flags: "comment notify=notifiedUserId[]"},
	"issue delete":          {method: "DELETE", path: "issues/{issue}", args: []string{"issue"}, flags: "yes!"},
	"issue close":           {method: "PATCH", path: "issues/{issue}", args: []string{"issue"}, flags: "comment notify=notifiedUserId[] resolution=resolutionId"},
	"issue list":            query("issues", issueFilters+" "+page+" order sort type=issueTypeId[] category=categoryId[] version=versionId[] milestone=milestoneId[] resolution=resolutionId[] parent-issue=parentIssueId[] start-since=startDateSince start-until=startDateUntil"),
	"issue count":           query("issues/count", issueFilters),
	"issue view":            query("issues/{issue}", "comments!", "issue"),
	"issue comment":         {method: "POST", path: "issues/{issue}/comments", args: []string{"issue"}, flags: "body=content notify=notifiedUserId[] attachment=attachmentId[] list!"},
	"issue attachments":     get("issues/{issue}/attachments", "issue"),
	"document edit":         {method: "PATCH", path: "documents/{document}", args: []string{"document"}, flags: "title emoji body=content body-file"},
	"document delete":       {method: "DELETE", path: "documents/{document}", args: []string{"document"}, flags: "yes!"},
	"document create":       {method: "POST", path: "documents", flags: "project=projectId title body=content emoji parent-id=parentId add-last!=addLast"},
	"document attachments":  {method: "GET", path: "documents/{document}", args: []string{"document"}},
	"document list":         query("documents", "project-ids=projectId[] keyword sort order "+page),
	"document tree":         query("documents/tree", "project=projectIdOrKey"),
	"document view":         get("documents/{document}", "document"),
	"notification list":     query("notifications", idPage),
	"notification count":    query("notifications/count", "already-read=alreadyRead resource-already-read=resourceAlreadyRead"),
	"notification read":     {method: "POST", path: "notifications/{id}/markAsRead", args: []string{"id"}},
	"notification read-all": {method: "POST", path: "notifications/markAsRead"},
	"repo clone":            {method: "GET", path: "projects/{project}/git/repositories/{repository}", args: []string{"repository"}, flags: "directory http!"},
	"repo list":             get("projects/{project}/git/repositories"),
	"repo view":             get("projects/{project}/git/repositories/{repository}", "repository"),
	"pr status":             {method: "GET", path: "projects/{project}/git/repositories/{repo}/pullRequests"},
	"pr edit":               {method: "PATCH", path: "projects/{project}/git/repositories/{repo}/pullRequests/{number}", args: []string{"number"}, flags: "title=summary body=description assignee=assigneeId issue=issueId comment notify=notifiedUserId[]"},
	"pr create":             {method: "POST", path: "projects/{project}/git/repositories/{repo}/pullRequests", flags: "base head=branch title=summary body=description assignee=assigneeId issue=issueId notify=notifiedUserId[] attachment=attachmentId[]"},
	"pr comment":            {method: "POST", path: "projects/{project}/git/repositories/{repo}/pullRequests/{number}/comments", args: []string{"number"}, flags: "body=content notify=notifiedUserId[] list! edit-last!"},
	"pr list":               query("projects/{project}/git/repositories/{repo}/pullRequests", page+" status=prStatus[] assignee=assigneeId[] issue=issueId[] created-user=createdUserId[]"),
	"pr count":              query("projects/{project}/git/repositories/{repo}/pullRequests/count", "status=prStatus[] assignee=assigneeId[] issue=issueId[] created-user=createdUserId[]"),
	"pr view":               get("projects/{project}/git/repositories/{repo}/pullRequests/{number}", "number"),
	"pr comments":           query("projects/{project}/git/repositories/{repo}/pullRequests/{number}/comments", idPage, "number"),
	"team list":             query("teams", page+" order"),
	"team view":             get("teams/{id}", "id"),
	"user list":             get("users"),
	"user me":               get("users/myself"),
	"user view":             get("users/{id}", "id"),
	"user activities":       query("users/{id}/activities", idPage+" activity-type=activityTypeId[]", "id"),
	"wiki edit":             {method: "PATCH", path: "wikis/{wiki}", args: []string{"wiki"}, flags: "name body=content mail-notify!=mailNotify"},
	"wiki delete":           {method: "DELETE", path: "wikis/{wiki}", args: []string{"wiki"}, flags: "mail-notify!=mailNotify yes!"},
	"wiki create":           {method: "POST", path: "wikis", flags: "project=projectId name body=content mail-notify!=mailNotify"},
	"wiki list":             query("wikis", "project=projectIdOrKey keyword"),
	"wiki count":            query("wikis/count", "project=projectIdOrKey"),
	"wiki tags":             query("wikis/tags", "project=projectIdOrKey"),
	"wiki view":             get("wikis/{id}", "id"),
	"wiki history":          query("wikis/{id}/history", idPage, "id"),
	"wiki attachments":      get("wikis/{id}/attachments", "id"),
	"category list":         get("projects/{project}/categories"),
	"category create":       {method: "POST", path: "projects/{project}/categories", flags: "name"},
	"category edit":         {method: "PATCH", path: "projects/{project}/categories/{category}", args: []string{"category"}, flags: "name"},
	"category delete":       {method: "DELETE", path: "projects/{project}/categories/{category}", args: []string{"category"}, flags: "yes!"},
	"milestone edit":        {method: "PATCH", path: "projects/{project}/versions/{milestone}", args: []string{"milestone"}, flags: "name description start-date=startDate release-due-date=releaseDueDate archived!"},
	"milestone delete":      {method: "DELETE", path: "projects/{project}/versions/{milestone}", args: []string{"milestone"}, flags: "yes!"},
	"milestone create":      {method: "POST", path: "projects/{project}/versions", flags: "name description start-date=startDate release-due-date=releaseDueDate"},
	"milestone list":        get("projects/{project}/versions"),
	"issue-type edit":       {method: "PATCH", path: "projects/{project}/issueTypes/{issueType}", args: []string{"issueType"}, flags: "name color"},
	"issue-type delete":     {method: "DELETE", path: "projects/{project}/issueTypes/{issueType}", args: []string{"issueType"}, flags: "substitute-issue-type-id=substituteIssueTypeId yes!"},
	"issue-type create":     {method: "POST", path: "projects/{project}/issueTypes", flags: "name color"},
	"issue-type list":       get("projects/{project}/issueTypes"),
	"space activities":      query("space/activities", idPage+" activity-type=activityTypeId[]"),
	"status edit":           {method: "PATCH", path: "projects/{project}/statuses/{status}", args: []string{"status"}, flags: "name color"},
	"status delete":         {method: "DELETE", path: "projects/{project}/statuses/{status}", args: []string{"status"}, flags: "substitute-status-id=substituteStatusId yes!"},
	"status create":         {method: "POST", path: "projects/{project}/statuses", flags: "name color"},
	"status list":           get("projects/{project}/statuses"),
	"star remove":           {method: "DELETE", path: "stars/{star}", args: []string{"star"}},
	"star add":              {method: "POST", path: "stars", flags: "issue=issueId comment=commentId wiki=wikiId pr-comment=pullRequestCommentId"},
	"star list":             get("users/{user?}/stars", "user?"),
	"star count":            query("users/{user?}/stars/count", "since until", "user?"),
	"watching delete":       {method: "DELETE", path: "watchings/{watching}", args: []string{"watching"}, flags: "yes!"},
	"watching add":          {method: "POST", path: "watchings", flags: "issue=issueIdOrKey note"},
	"watching list":         get("users/{user?}/watchings"),
	"watching view":         get("watchings/{id}", "id"),
	"watching read":         {method: "POST", path: "watchings/{id}/markAsRead", args: []string{"id"}},
	"issue create":          {method: "POST", path: "issues", flags: "project=projectId " + issueFields},
	"issue edit":            {method: "PATCH", path: "issues/{issue}", args: []string{"issue"}, flags: issueFields + " status=statusId resolution=resolutionId comment"},
}

var aliases = map[string]string{
	"p": "project", "R": "repo", "X": "method", "f": "field", "F": "raw-field",
	"b": "body", "t": "title", "d": "description", "c": "comment", "S": "status", "P": "priority", "T": "type", "a": "assignee",
	"k": "keyword", "L": "count", "s": "space", "m": "method", "n": "no-browser", "w": "web",
}

type optionKind int

const (
	value optionKind = iota
	toggle
)

type option struct {
	kind optionKind
	key  string
}

func optionsFor(name string, cmd command) map[string]option {
	opts := map[string]option{
		"space": {}, "json": {},
	}
	for _, name := range []string{"project", "repo"} {
		if strings.Contains(cmd.path, "{"+name+"}") {
			opts[name] = option{}
		}
	}
	for _, spec := range strings.Fields(cmd.flags) {
		name, key, ok := strings.Cut(spec, "=")
		kind := value
		if strings.HasSuffix(name, "!") {
			name, kind = strings.TrimSuffix(name, "!"), toggle
		}
		if !ok {
			key = name
		}
		opts[name] = option{kind, key}
	}
	if _, ok := opts["project-ids"]; ok {
		opts["project"] = opts["project-ids"]
		delete(opts, "project-ids")
	}
	if strings.HasPrefix(name, "auth ") || name == "browse" {
		delete(opts, "json")
	}
	if name == "api" {
		for _, name := range []string{"method", "field", "raw-field"} {
			opts[name] = option{}
		}
		opts["silent"] = option{kind: toggle}
	}
	return opts
}

func last(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

func execute(ctx context.Context, name string, cmd command, opts map[string]option, flags map[string][]string, positional []string, env func(string) string, in io.Reader, out io.Writer, httpClient *http.Client) error {
	required := len(cmd.args)
	if required > 0 && strings.HasSuffix(cmd.args[required-1], "?") {
		required--
	}
	if len(positional) < required || len(positional) > len(cmd.args) {
		return fmt.Errorf("usage: %s", usage(name, cmd))
	}
	host := last(flags["space"])
	auth := authSession{env: env, in: in, out: out, httpClient: httpClient}
	if strings.HasPrefix(name, "auth ") {
		return auth.run(ctx, name, host, flags)
	}
	switch name {
	case "browse":
		return auth.browse(ctx, host, last(positional), flags)
	case "dashboard":
		return auth.dashboard(ctx, host, flags)
	}
	if strings.HasPrefix(name, "category ") {
		proceed, err := prepareCategory(name, flags, positional, env, in, out)
		if err != nil || !proceed {
			return err
		}
	}
	rules, groupCommand := groupCommandInputs[name]
	if groupCommand {
		proceed, err := prepareGroupInputs(rules, flags, positional, env, in, out)
		if err != nil || !proceed {
			return err
		}
	}
	client, err := auth.client(ctx, host)
	if err != nil {
		return err
	}

	method, path := cmd.method, cmd.path
	params := backlog.Params{}
	if name == "api" {
		method = strings.ToUpper(last(flags["method"]))
		switch method {
		case "":
			method = "GET"
		case "GET", "POST", "PUT", "PATCH", "DELETE":
		default:
			return fmt.Errorf("unsupported HTTP method %q", method)
		}
		path = strings.TrimPrefix(strings.TrimPrefix(positional[0], "/"), "api/v2/")
		params, err = apiFields(flags, in)
	} else {
		if name == "issue create" {
			for _, field := range []string{"title", "type", "priority"} {
				if last(flags[field]) == "" {
					return fmt.Errorf("--%s is required", field)
				}
			}
		}
		path, params, err = prepare(ctx, client, cmd, opts, flags, positional, env)
		if name == "issue comment" {
			if flags["list"] != nil {
				if flags["body"] != nil || flags["notify"] != nil || flags["attachment"] != nil {
					return errors.New("--list cannot be used with --body, --notify or --attachment")
				}
				method = "GET"
			} else if last(flags["body"]) == "" {
				return errors.New("--body is required")
			}
		}
	}
	if err != nil {
		return err
	}
	if groupCommand {
		return runGroupCommand(ctx, name, client, method, path, params, flags, in, out)
	}
	data, err := request(ctx, client, method, path, params, flags["silent"] != nil)
	if err != nil || len(data) == 0 {
		return err
	}
	if name == "issue view" && flags["comments"] != nil {
		comments, err := request(ctx, client, "GET", path+"/comments", nil, false)
		if err != nil {
			return err
		}
		var issue map[string]json.RawMessage
		if err := json.Unmarshal(data, &issue); err != nil {
			return err
		}
		if issue == nil {
			return errors.New("expected an issue object")
		}
		issue["comments"] = comments
		data, err = json.Marshal(issue)
		if err != nil {
			return err
		}
	}
	return output(out, data, last(flags["json"]))
}

func prepare(ctx context.Context, client *backlog.Client, cmd command, opts map[string]option, flags map[string][]string, args []string, env func(string) string) (string, backlog.Params, error) {
	path := cmd.path
	for i, arg := range args {
		path = strings.ReplaceAll(path, "{"+cmd.args[i]+"}", url.PathEscape(arg))
	}
	if strings.Contains(path, "{user?}") {
		me, err := client.GetMyself(ctx)
		if err != nil {
			return "", nil, err
		}
		path = strings.ReplaceAll(path, "{user?}", fmt.Sprint(me.ID))
	}
	params := backlog.Params{}
	for _, name := range []string{"project", "repo"} {
		val := last(flags[name])
		if val == "" {
			val = env("BACKLOG_" + strings.ToUpper(name))
		}
		if strings.Contains(path, "{"+name+"}") {
			if val == "" {
				return "", nil, fmt.Errorf("--%s is required", name)
			}
			path = strings.ReplaceAll(path, "{"+name+"}", url.PathEscape(val))
		}
		switch opts[name].key {
		case "projectIdOrKey":
			if val == "" {
				return "", nil, errors.New("--project is required")
			}
			params["projectIdOrKey"] = val
		case "projectId", "projectId[]":
			if val == "" && (path == "documents" || opts[name].key == "projectId") {
				return "", nil, errors.New("--project is required")
			}
			if val != "" {
				ids, err := projectIDs(ctx, client, val)
				if err != nil {
					return "", nil, err
				}
				if opts[name].key == "projectId" {
					if len(ids) != 1 {
						return "", nil, errors.New("--project expects a single project")
					}
					params["projectId"] = ids[0]
				} else {
					params["projectId"] = ids
				}
			}
		}
	}
	for name, values := range flags {
		key := opts[name].key
		switch name {
		case "project", "repo", "comments", "list", "yes", "edit-last", "body-file", "directory", "http":
			continue
		}
		if key == "" {
			continue
		}
		switch key {
		case "alreadyRead", "resourceAlreadyRead":
			switch last(values) {
			case "read":
				params[key] = true
			case "unread":
				params[key] = false
			case "all":
			default:
				return "", nil, fmt.Errorf("--%s expects read, unread or all", name)
			}
		case "prStatus[]":
			ids := make([]string, 0, len(values))
			for _, val := range values {
				id, ok := map[string]string{"open": "1", "closed": "2", "merged": "3"}[strings.ToLower(val)]
				if !ok {
					return "", nil, fmt.Errorf("unknown pull request status %q", val)
				}
				ids = append(ids, id)
			}
			params["statusId"] = ids
		case "priorityId", "priorityId[]":
			ids := make([]string, 0, len(values))
			for _, val := range values {
				id, ok := map[string]string{"high": "2", "normal": "3", "low": "4"}[strings.ToLower(val)]
				if !ok {
					return "", nil, fmt.Errorf("unknown priority %q", val)
				}
				ids = append(ids, id)
			}
			if key == "priorityId" {
				params[key] = ids[len(ids)-1]
			} else {
				params["priorityId"] = ids
			}
		case "assigneeId", "assigneeId[]":
			var ids []string
			for _, val := range values {
				for _, assignee := range strings.Split(val, ",") {
					if assignee == "@me" {
						me, err := client.GetMyself(ctx)
						if err != nil {
							return "", nil, err
						}
						assignee = fmt.Sprint(me.ID)
					}
					ids = append(ids, assignee)
				}
			}
			if key == "assigneeId" {
				params[key] = ids[len(ids)-1]
			} else {
				params["assigneeId"] = ids
			}
		default:
			if strings.HasSuffix(key, "[]") {
				params[strings.TrimSuffix(key, "[]")] = values
			} else {
				params[key] = last(values)
			}
		}
	}
	return path, params, nil
}

func usage(name string, cmd command) string {
	return strings.TrimSpace("backlog-cli "+name+" "+argsUsage(cmd)) + " [options]"
}

func argsUsage(cmd command) string {
	var args []string
	for _, arg := range cmd.args {
		if optional, ok := strings.CutSuffix(arg, "?"); ok {
			args = append(args, "["+optional+"]")
		} else {
			args = append(args, "<"+arg+">")
		}
	}
	return strings.Join(args, " ")
}
