package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestIssueListResolvesProjectKey(t *testing.T) {
	client := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Backlog-API-Key"); got != "test-key" {
			t.Errorf("API key = %q", got)
		}
		switch r.URL.Path {
		case "/api/v2/projects/APP":
			fmt.Fprint(w, `{"id":42}`)
		case "/api/v2/issues":
			query := r.URL.Query()
			if got := query["projectId[]"]; !reflect.DeepEqual(got, []string{"42", "43"}) {
				t.Errorf("projects = %v", got)
			}
			if got := query["statusId[]"]; !reflect.DeepEqual(got, []string{"1", "2"}) {
				t.Errorf("statuses = %v", got)
			}
			fmt.Fprint(w, `[{"id":9007199254740993,"summary":"one"}]`)
		default:
			http.NotFound(w, r)
		}
	})
	var out bytes.Buffer
	args := []string{"issue", "list", "-p", "APP,43", "-S", "1", "--status", "2", "--json", "id"}
	if err := run(t.Context(), args, testEnv, strings.NewReader(""), &out, client); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "9007199254740993") || strings.Contains(out.String(), "summary") {
		t.Fatalf("unexpected output: %s", &out)
	}
}

func TestAPIUsesFormAndPreservesFieldText(t *testing.T) {
	client := newTestClient(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PATCH" || r.URL.Path != "/api/v2/issues/APP-1" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if got := r.PostForm["categoryId[]"]; !reflect.DeepEqual(got, []string{"0042", "1"}) {
			t.Errorf("categories = %v", got)
		}
		if got := r.PostForm.Get("description"); got != "one\ntwo\n" {
			t.Errorf("description = %q", got)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	var out bytes.Buffer
	args := []string{"api", "/api/v2/issues/APP-1", "-X", "patch", "-f", "description=@-", "-f", "categoryId[]=0042", "-F", "categoryId=1"}
	if err := run(t.Context(), args, testEnv, strings.NewReader("one\ntwo\n"), &out, client); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("unexpected output: %s", &out)
	}
}

func testEnv(key string) string {
	return map[string]string{"BACKLOG_SPACE": "example.backlog.jp", "BACKLOG_API_KEY": "test-key"}[key]
}

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func newTestClient(handler http.HandlerFunc) *http.Client {
	return &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, r)
		return recorder.Result(), nil
	})}
}
