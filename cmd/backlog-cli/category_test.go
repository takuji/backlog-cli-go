package main

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestCategoryCommands(t *testing.T) {
	const collection = "/api/v2/projects/APP/categories"
	for _, tc := range []struct {
		args                          []string
		method, path, name, wantError string
	}{
		{args: []string{"list"}, method: "GET", path: collection},
		{args: []string{"create", "-p", "APP", "-n", "Bug, Report"}, method: "POST", path: collection, name: "Bug, Report"},
		{args: []string{"edit", "42", "--name", "New name"}, method: "PATCH", path: collection + "/42", name: "New name"},
		{args: []string{"delete", "42", "--yes"}, method: "DELETE", path: collection + "/42"},
		{args: []string{"delete", "42"}, wantError: "--yes"},
		{args: []string{"delete", "invalid", "--yes"}, wantError: "positive integer"},
		{args: []string{"create"}, wantError: "--name"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			env := func(key string) string {
				if key == "BACKLOG_PROJECT" {
					return "APP"
				}
				return testEnv(key)
			}
			calls := 0
			client := newTestClient(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.RawQuery != "" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				if r.PostForm.Get("name") != tc.name || r.PostForm.Has("yes") {
					t.Errorf("unexpected form: %v", r.PostForm)
				}
				if r.Method == http.MethodGet {
					fmt.Fprint(w, `[{"id":42,"name":"Category"}]`)
				} else {
					fmt.Fprint(w, `{"id":42,"name":"Category"}`)
				}
			})
			var out bytes.Buffer
			args := append([]string{"category"}, tc.args...)
			args = append(args, "--json=id")
			err := run(t.Context(), args, env, strings.NewReader(""), &out, client)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || calls != 0 {
					t.Fatalf("error = %v, API calls = %d; want %q with no API calls", err, calls, tc.wantError)
				}
				return
			}
			if err != nil || calls != 1 || !strings.Contains(out.String(), `"id": 42`) || strings.Contains(out.String(), `"name"`) {
				t.Fatalf("error = %v, API calls = %d, output = %q", err, calls, out.String())
			}
		})
	}
}
