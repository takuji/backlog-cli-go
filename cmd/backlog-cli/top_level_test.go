package main

import (
	"bytes"
	"fmt"
	"net/http"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestBrowseURLs(t *testing.T) {
	t.Chdir(t.TempDir())
	env := func(key string) string {
		if key == "BACKLOG_SPACE" {
			return "example.backlog.jp"
		}
		return ""
	}
	check := func(want string, args ...string) {
		t.Helper()
		var out bytes.Buffer
		err := run(t.Context(), append([]string{"browse", "-n"}, args...), env, strings.NewReader(""), &out, nil)
		if err != nil || out.String() != want+"\n" {
			t.Fatalf("browse %v = %q, %v; want %s", args, out.String(), err, want)
		}
	}
	check("https://example.backlog.jp/dashboard")
	check("https://example.backlog.jp/view/APP-42", "APP-42")
	check("https://example.backlog.jp/board/APP", "-p", "APP", "--board")

	git := func(args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(t.Context(), "git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-b", "main")
	git("remote", "add", "origin", "git@other.git.backlog.com:/APP/repo.git")
	check("https://other.backlog.com/git/APP/repo")
	check("https://other.backlog.com/view/APP-42", "42")
	check("https://other.backlog.com/git/APP/repo/blob/develop/src/main.go#42", "-b", "develop", "src/main.go:42")
	check("https://other.backlog.com/git/APP/repo/tree/main/src", "src/")
}

func TestDashboardOutput(t *testing.T) {
	client := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		switch r.URL.Path {
		case "/api/v2/users/myself":
			fmt.Fprint(w, `{"name":"Tester"}`)
		case "/api/v2/notifications/count":
			if query.Get("alreadyRead") != "false" || query.Get("resourceAlreadyRead") != "false" {
				t.Errorf("unexpected notification query: %v", query)
			}
			fmt.Fprint(w, `{"count":2}`)
		case "/api/v2/issues":
			if !reflect.DeepEqual(query["statusId[]"], []string{"1", "2", "3"}) ||
				query.Get("assigneeId[]") != "-1" || query.Get("count") != "20" ||
				query.Get("sort") != "dueDate" || query.Get("order") != "asc" {
				t.Errorf("unexpected issue query: %v", query)
			}
			fmt.Fprint(w, `[{"issueKey":"APP-1","summary":"Test","status":{"name":"Open"}}]`)
		case "/api/v2/projects":
			if query.Get("all") != "false" {
				t.Errorf("unexpected project query: %v", query)
			}
			fmt.Fprint(w, `[{"projectKey":"APP","name":"Application"}]`)
		default:
			http.NotFound(w, r)
		}
	})
	var out bytes.Buffer
	if err := run(t.Context(), []string{"dashboard"}, testEnv, strings.NewReader(""), &out, client); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Tester", "Unread notifications: 2", "APP-1", "Open", "Application"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("dashboard output did not contain %q: %s", want, &out)
		}
	}
	out.Reset()
	if err := run(t.Context(), []string{"dashboard", "--json", "notifications"}, testEnv, strings.NewReader(""), &out, client); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"count": 2`) || strings.Contains(out.String(), `"issues"`) {
		t.Fatalf("unexpected filtered JSON: %s", &out)
	}
}

func TestShellCompletion(t *testing.T) {
	env := func(string) string { return "" }
	for _, shell := range []string{"bash", "zsh", "fish"} {
		var out bytes.Buffer
		err := run(t.Context(), []string{"completion", shell}, env, strings.NewReader(""), &out, nil)
		if err != nil || !strings.Contains(out.String(), "backlog-cli") {
			t.Errorf("completion %s did not generate a backlog-cli script: %v", shell, err)
		}
	}
	var out bytes.Buffer
	err := run(t.Context(), []string{"auth", "--generate-shell-completion"}, env, strings.NewReader(""), &out, nil)
	if err != nil || !strings.Contains(out.String(), "login") {
		t.Fatalf("auth completions = %q, %v", out.String(), err)
	}
}
