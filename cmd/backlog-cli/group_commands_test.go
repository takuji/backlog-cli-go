package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestRemainingGroupCommands(t *testing.T) {
	const project = "projects/APP"
	const repo = project + "/git/repositories/app"
	const prs = repo + "/pullRequests"
	type requestSpec struct {
		method, path, fields, response string
	}
	cases := []struct {
		args, input string
		want        string
		requests    []requestSpec
	}{
		{"document attachments doc", "", `"id": 8`, []requestSpec{{"GET", "documents/doc", "", `{"attachments":[{"id":8}]}`}}},
		{"document create -p 7 --title Notes --parent-id parent --add-last", "One\n", "", []requestSpec{{"POST", "documents", "projectId=7&title=Notes&parentId=parent&addLast=true&content=One%0A", "{}"}}},
		{"document delete doc --yes", "", "", []requestSpec{{"DELETE", "documents/doc", "", "{}"}}},
		{"document edit doc --title Notes", "", "", []requestSpec{{"PATCH", "documents/doc", "title=Notes", "{}"}}},
		{"document edit doc --body-file -", "    code\n\n", "", []requestSpec{{"PATCH", "documents/doc/content", "content=++++code%0A%0A", "{}"}}},
		{"issue close APP-1 --resolution duplicate --notify 2,3", "", "", []requestSpec{{"PATCH", "issues/APP-1", "statusId=4&resolutionId=3&notifiedUserId[]=2&notifiedUserId[]=3", "{}"}}},
		{"issue delete APP-1 --yes", "", "", []requestSpec{{"DELETE", "issues/APP-1", "", "{}"}}},
		{"issue reopen APP-1 -c Reopen", "", "", []requestSpec{{"PATCH", "issues/APP-1", "statusId=1&comment=Reopen", "{}"}}},
		{"issue status --json", "", `"issues": []`, []requestSpec{{"GET", "users/myself", "", `{"id":7,"name":"Tester"}`}, {"GET", "issues", "assigneeId[]=7&count=100", "[]"}}},
		{"issue-type create -n Bug --color #e30000", "", "", []requestSpec{{"POST", project + "/issueTypes", "name=Bug&color=%23e30000", "{}"}}},
		{"issue-type delete 8 --substitute-issue-type-id 4 --yes", "", "", []requestSpec{{"DELETE", project + "/issueTypes/8", "substituteIssueTypeId=4", "{}"}}},
		{"issue-type edit 8 -n Bug", "", "", []requestSpec{{"PATCH", project + "/issueTypes/8", "name=Bug", "{}"}}},
		{"milestone create -n Release --release-due-date 2026-12-31", "", "", []requestSpec{{"POST", project + "/versions", "name=Release&releaseDueDate=2026-12-31", "{}"}}},
		{"milestone delete 8 --yes", "", "", []requestSpec{{"DELETE", project + "/versions/8", "", "{}"}}},
		{"milestone edit 8 --archived", "", "", []requestSpec{{"PATCH", project + "/versions/8", "archived=true", "{}"}}},
		{"pr comment 8", "Looks good.\n", "", []requestSpec{{"POST", prs + "/8/comments", "content=Looks+good.%0A", "{}"}}},
		{"pr comment 8 --list", "", "", []requestSpec{{"GET", prs + "/8/comments", "order=asc", "[]"}}},
		{"pr comment 8 --edit-last -b Updated", "", "", []requestSpec{
			{"GET", "users/myself", "", `{"id":7}`},
			{"GET", prs + "/8/comments", "order=desc&count=100", `[{"id":9,"createdUser":{"id":8}},{"id":6,"createdUser":{"id":7}}]`},
			{"PATCH", prs + "/8/comments/6", "content=Updated", "{}"},
		}},
		{"pr create --base main --head feature -t Feature -b Body --issue APP-1", "", "", []requestSpec{
			{"GET", "issues/APP-1", "", `{"id":10}`},
			{"POST", prs, "base=main&branch=feature&summary=Feature&description=Body&issueId=10", "{}"},
		}},
		{"pr edit 8 -t Updated --assignee @me", "", "", []requestSpec{{"GET", "users/myself", "", `{"id":7}`}, {"PATCH", prs + "/8", "summary=Updated&assigneeId=7", "{}"}}},
		{"pr status --json", "", `"pullRequests": []`, []requestSpec{{"GET", "users/myself", "", `{"id":7}`}, {"GET", prs, "assigneeId[]=7&statusId[]=1&statusId[]=2&statusId[]=3&count=100", "[]"}}},
		{"project add-user --user-id 8", "", "", []requestSpec{{"POST", project + "/users", "userId=8", "{}"}}},
		{"project create -k APP -n Application", "", "", []requestSpec{{"POST", "projects", "key=APP&name=Application&chartEnabled=false&subtaskingEnabled=false&textFormattingRule=markdown", "{}"}}},
		{"project delete --yes", "", "", []requestSpec{{"DELETE", project, "", "{}"}}},
		{"project edit --chart-enabled", "", "", []requestSpec{{"PATCH", project, "chartEnabled=true", "{}"}}},
		{"project remove-user --user-id 8", "", "", []requestSpec{{"DELETE", project + "/users", "userId=8", "{}"}}},
		{"repo clone app --json", "", `"name": "app"`, []requestSpec{{"GET", repo, "", `{"name":"app"}`}}},
		{"star add --pr-comment 8", "", "Star added.", []requestSpec{{"POST", "stars", "pullRequestCommentId=8", ""}}},
		{"star remove 8", "", "Star removed.", []requestSpec{{"DELETE", "stars/8", "", ""}}},
		{"status create -n Testing --color #e87758", "", "", []requestSpec{{"POST", project + "/statuses", "name=Testing&color=%23e87758", "{}"}}},
		{"status delete 8 --substitute-status-id 4 --yes", "", "", []requestSpec{{"DELETE", project + "/statuses/8", "substituteStatusId=4", "{}"}}},
		{"status edit 8 -n Testing", "", "", []requestSpec{{"PATCH", project + "/statuses/8", "name=Testing", "{}"}}},
		{"watching add --issue APP-1", "", "", []requestSpec{{"POST", "watchings", "issueIdOrKey=APP-1&note=", "{}"}}},
		{"watching delete 8 --yes", "", "", []requestSpec{{"DELETE", "watchings/8", "", "{}"}}},
		{"wiki create -p 7 -n Page --mail-notify", "", "", []requestSpec{{"POST", "wikis", "projectId=7&name=Page&mailNotify=true&content=", "{}"}}},
		{"wiki delete 8 --yes", "", "", []requestSpec{{"DELETE", "wikis/8", "mailNotify=false", "{}"}}},
		{"wiki edit 8 -b Body", "", "", []requestSpec{{"PATCH", "wikis/8", "content=Body", "{}"}}},
	}
	for _, tc := range cases {
		t.Run(tc.args, func(t *testing.T) {
			args := strings.Fields(tc.args)
			env := func(key string) string {
				switch key {
				case "BACKLOG_PROJECT":
					return "APP"
				case "BACKLOG_REPO":
					return "app"
				default:
					return testEnv(key)
				}
			}
			index := 0
			client := newTestClient(func(w http.ResponseWriter, r *http.Request) {
				if index >= len(tc.requests) {
					t.Fatalf("unexpected extra request: %s %s", r.Method, r.URL)
				}
				expected := tc.requests[index]
				index++
				if r.Method != expected.method || r.URL.Path != "/api/v2/"+expected.path {
					t.Errorf("request = %s %s; want %s /api/v2/%s", r.Method, r.URL, expected.method, expected.path)
				}
				if err := r.ParseForm(); err != nil {
					t.Fatal(err)
				}
				got := r.Form
				if r.Method == http.MethodDelete {
					// net/http handles DELETE form bodies only when explicitly parsed.
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Fatal(err)
					}
					got, _ = url.ParseQuery(string(body))
				}
				want, err := url.ParseQuery(expected.fields)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("form = %v; want %v (%v)", got, want, err)
				}
				if expected.response == "" {
					w.WriteHeader(http.StatusNoContent)
				} else {
					fmt.Fprint(w, expected.response)
				}
			})
			var out bytes.Buffer
			if err := run(t.Context(), args, env, strings.NewReader(tc.input), &out, client); err != nil {
				t.Fatal(err)
			}
			if index != len(tc.requests) || !strings.Contains(out.String(), tc.want) {
				t.Fatalf("requests = %d, output = %s, want %d requests and %q", index, &out, len(tc.requests), tc.want)
			}
			if args[len(args)-1] == "--yes" {
				index = 0
				err := run(t.Context(), args[:len(args)-1], env, strings.NewReader(""), &out, client)
				if err == nil || !strings.Contains(err.Error(), "--yes") || index != 0 {
					t.Fatalf("unconfirmed deletion: error = %v, API requests = %d", err, index)
				}
			}
		})
	}

}

func TestRepoCloneInvokesGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	gitScript := "#!/bin/sh\nprintf '%s\\n' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(gitScript), 0700); err != nil {
		t.Fatal(err)
	}
	client := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/projects/APP/git/repositories/app" {
			t.Fatalf("unexpected request: %s", r.URL)
		}
		fmt.Fprint(w, `{"sshUrl":"git@example.git.backlog.jp:/APP/app.git","httpUrl":"https://example.backlog.jp/git/APP/app.git"}`)
	})
	for _, tc := range []struct{ flag, url string }{
		{"", "git@example.git.backlog.jp:/APP/app.git"},
		{"--http", "https://example.backlog.jp/git/APP/app.git"},
	} {
		args := []string{"repo", "clone", "app", "-p", "APP", "-d", "my checkout"}
		if tc.flag != "" {
			args = append(args, tc.flag)
		}
		var out bytes.Buffer
		if err := run(t.Context(), args, testEnv, strings.NewReader(""), &out, client); err != nil {
			t.Fatal(err)
		}
		want := "clone\n--\n" + tc.url + "\nmy checkout\n"
		if !strings.HasSuffix(out.String(), want) {
			t.Fatalf("git arguments = %q; want suffix %q", out.String(), want)
		}
	}
}
