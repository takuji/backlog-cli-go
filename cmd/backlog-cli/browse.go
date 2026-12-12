package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"path"
	"regexp"
	"strings"

	backlog "github.com/takuji/backlog-api-client-go"
)

var (
	issueKeyPattern    = regexp.MustCompile(`^[A-Z][A-Z0-9_]+-[0-9]+$`)
	issueNumberPattern = regexp.MustCompile(`^[0-9]+$`)
	fileLinePattern    = regexp.MustCompile(`^(.+):([0-9]+)$`)
	webRemotePattern   = regexp.MustCompile(`^https?://([a-zA-Z0-9-]+\.backlog\.(?:com|jp))/git/([^/]+)/([^/]+)$`)
	sshRemotePattern   = regexp.MustCompile(`^(?:ssh://)?[^/@]+@([a-zA-Z0-9-]+)\.git\.(backlog\.(?:com|jp))(?::/?|/)([^/]+)/([^/]+)$`)
)

type browseRepo struct {
	host, project, name    string
	branch, commit, prefix string
}

func parseBrowseRemote(remote string) browseRepo {
	if m := webRemotePattern.FindStringSubmatch(remote); m != nil {
		return browseRepo{host: m[1], project: m[2], name: strings.TrimSuffix(m[3], ".git")}
	}
	if m := sshRemotePattern.FindStringSubmatch(remote); m != nil {
		return browseRepo{host: m[1] + "." + m[2], project: m[3], name: strings.TrimSuffix(m[4], ".git")}
	}
	return browseRepo{}
}

func gitBrowseContext(ctx context.Context) browseRepo {
	git := func(args ...string) string {
		result, err := exec.CommandContext(ctx, "git", args...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimRight(string(result), "\r\n")
	}
	repo := parseBrowseRemote(git("remote", "get-url", "origin"))
	if repo.host != "" {
		repo.branch = git("symbolic-ref", "--quiet", "--short", "HEAD")
		repo.commit = git("rev-parse", "HEAD")
		repo.prefix = git("rev-parse", "--show-prefix")
	}
	return repo
}

func (a authSession) webOrigin(host string) (string, error) {
	if host == "" {
		host = a.env("BACKLOG_SPACE")
	}
	if host == "" {
		file, err := a.storePath()
		if err != nil {
			return "", err
		}
		store, err := readAuthStore(file)
		if err != nil {
			return "", err
		}
		host = store.Active
	}
	if host == "" {
		return "", errors.New("pass --space, set BACKLOG_SPACE, or run backlog-cli auth login")
	}
	client, err := backlog.NewClient(backlog.Config{Host: host})
	if err != nil {
		return "", err
	}
	return client.WebAppBaseURL(), nil
}

func (a authSession) showWebPage(ctx context.Context, target string, noBrowser bool) error {
	if noBrowser {
		_, err := fmt.Fprintln(a.out, target)
		return err
	}
	if err := openBrowser(ctx, target); err != nil {
		return fmt.Errorf("open %s in browser: %w", target, err)
	}
	_, err := fmt.Fprintf(a.out, "Opened %s in your browser.\n", target)
	return err
}

func (a authSession) browse(ctx context.Context, host, target string, flags map[string][]string) error {
	repo := gitBrowseContext(ctx)
	if repo.host != "" {
		host = repo.host
	}
	project := last(flags["project"])
	if project == "" {
		project = a.env("BACKLOG_PROJECT")
	}
	targetPath, err := browsePath(target, project, repo, flags)
	if err != nil {
		return err
	}
	origin, err := a.webOrigin(host)
	if err != nil {
		return err
	}
	return a.showWebPage(ctx, origin+targetPath, flags["no-browser"] != nil)
}

func browsePath(target, project string, repo browseRepo, flags map[string][]string) (string, error) {
	if issueKeyPattern.MatchString(target) {
		return "/view/" + target, nil
	}
	if project == "" {
		project = repo.project
	}
	if issueNumberPattern.MatchString(target) {
		if project == "" {
			return "", errors.New("use --project or run inside a Backlog repository to resolve an issue number")
		}
		return "/view/" + url.PathEscape(project+"-"+target), nil
	}
	if line := fileLinePattern.FindStringSubmatch(target); line != nil {
		return browseGitPath(repo, line[1], line[2], flags)
	}
	if strings.ContainsAny(target, "/.") {
		return browseGitPath(repo, target, "", flags)
	}
	if target != "" {
		project = target
	}
	if project != "" {
		sections := []struct{ flag, page string }{
			{"issues", "find"}, {"board", "board"}, {"gantt", "gantt"},
			{"wiki", "wiki"}, {"documents", "document"}, {"files", "file"},
			{"git", "git"}, {"svn", "subversion"},
		}
		for _, section := range sections {
			if flags[section.flag] != nil {
				return "/" + section.page + "/" + url.PathEscape(project), nil
			}
		}
		if flags["settings"] != nil {
			return "/EditProject.action?project.id=" + url.QueryEscape(project), nil
		}
	}
	if flags["branch"] != nil || flags["commit"] != nil {
		return browseGitPath(repo, target, "", flags)
	}
	if target != "" {
		return "/projects/" + url.PathEscape(target), nil
	}
	if repo.host != "" {
		return repo.webPath(), nil
	}
	return "/dashboard", nil
}

func (r browseRepo) webPath() string {
	return "/git/" + url.PathEscape(r.project) + "/" + url.PathEscape(r.name)
}

func browseGitPath(repo browseRepo, target, line string, flags map[string][]string) (string, error) {
	if repo.host == "" {
		return "", errors.New("run inside a Backlog Git repository to browse files or revisions")
	}
	ref := last(flags["branch"])
	if flags["commit"] != nil {
		if repo.commit == "" {
			return "", errors.New("could not determine the latest Git commit")
		}
		if target == "" {
			return repo.webPath() + "/commit/" + repo.commit, nil
		}
		ref = repo.commit
	}
	if ref == "" {
		ref = repo.branch
	}
	if ref == "" {
		ref = "main"
	}
	if target == "" {
		return repo.webPath() + "/tree/" + escapeBrowsePath(ref), nil
	}
	file := path.Join(repo.prefix, target)
	if file == ".." || strings.HasPrefix(file, "../") || strings.HasPrefix(target, "/") {
		return "", errors.New("file path must be inside the repository")
	}
	if strings.HasSuffix(target, "/") {
		tree := repo.webPath() + "/tree/" + escapeBrowsePath(ref)
		if file != "." {
			tree += "/" + escapeBrowsePath(file)
		}
		return tree, nil
	}
	blob := repo.webPath() + "/blob/" + escapeBrowsePath(ref) + "/" + escapeBrowsePath(file)
	if line != "" {
		blob += "#" + line
	}
	return blob, nil
}

func escapeBrowsePath(value string) string {
	segments := strings.Split(value, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return strings.Join(segments, "/")
}
