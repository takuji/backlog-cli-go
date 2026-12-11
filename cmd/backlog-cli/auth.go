package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	backlog "github.com/takuji/backlog-api-client-go"
	"golang.org/x/term"
)

type credential struct {
	APIKey       string    `json:"apiKey,omitempty"`
	AccessToken  string    `json:"accessToken,omitempty"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	ClientID     string    `json:"clientId,omitempty"`
	ClientSecret string    `json:"clientSecret,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt,omitzero"`
}

func (c credential) token() string {
	if c.APIKey != "" {
		return c.APIKey
	}
	return c.AccessToken
}

type authSession struct {
	env        func(string) string
	in         io.Reader
	out        io.Writer
	httpClient *http.Client
}

func (a authSession) config(host string, c credential) backlog.Config {
	return backlog.Config{
		Host: host, APIKey: c.APIKey, AccessToken: c.AccessToken,
		UserAgent: "backlog-cli", Timeout: 30 * time.Second, HTTPClient: a.httpClient,
	}
}

func (a authSession) client(ctx context.Context, host string) (*backlog.Client, error) {
	if host == "" {
		host = a.env("BACKLOG_SPACE")
	}
	if host != "" && a.env("BACKLOG_API_KEY") != "" {
		return backlog.NewClient(a.config(host, credential{APIKey: a.env("BACKLOG_API_KEY")}))
	}
	path, err := a.storePath()
	if err != nil {
		return nil, err
	}
	store, err := readAuthStore(path)
	if err != nil {
		return nil, err
	}
	if host == "" {
		host = store.Active
	}
	if host == "" {
		return nil, errors.New("run backlog-cli auth login or set BACKLOG_SPACE and BACKLOG_API_KEY")
	}
	host, err = authHost(host)
	if err != nil {
		return nil, err
	}
	c := store.Spaces[host]
	if c.token() == "" {
		return nil, fmt.Errorf("no credentials for %s: run backlog-cli auth login or set BACKLOG_API_KEY", host)
	}
	if c.expiring() {
		c, err = a.refresh(ctx, path, host, false)
		if err != nil {
			return nil, err
		}
	}
	return backlog.NewClient(a.config(host, c))
}

func authHost(host string) (string, error) {
	client, err := backlog.NewClient(backlog.Config{Host: strings.TrimSpace(host)})
	if err != nil {
		return "", err
	}
	origin := strings.ToLower(client.WebAppBaseURL())
	if strings.HasPrefix(origin, "http://") {
		parsed, err := url.Parse(origin)
		if err != nil {
			return "", err
		}
		name := parsed.Hostname()
		if name != "localhost" && !net.ParseIP(name).IsLoopback() {
			return "", errors.New("use HTTPS for Backlog authentication")
		}
	}
	return strings.TrimPrefix(origin, "https://"), nil
}

func (a authSession) run(ctx context.Context, name, host string, flags map[string][]string) error {
	if host != "" {
		var err error
		host, err = authHost(host)
		if err != nil {
			return err
		}
	}
	path, err := a.storePath()
	if err != nil {
		return err
	}
	if name == "auth login" {
		return a.login(ctx, path, host, last(flags["method"]), flags["with-token"] != nil)
	}
	store, err := readAuthStore(path)
	if err != nil {
		return err
	}
	if name == "auth status" {
		return a.status(ctx, store, host, flags["show-token"] != nil)
	}
	if host == "" && (name == "auth switch" || name == "auth logout") {
		host, err = a.selectSpace(store)
		if err != nil {
			return err
		}
	}
	if host == "" {
		host = store.Active
	}
	c := store.Spaces[host]
	if c.token() == "" {
		return errors.New("no credentials for the selected space: run backlog-cli auth login")
	}
	switch name {
	case "auth token":
		if c.expiring() {
			c, err = a.refresh(ctx, path, host, false)
			if err != nil {
				return err
			}
		}
		_, err = io.WriteString(a.out, c.token())
		return err
	case "auth refresh":
		if _, err := a.refresh(ctx, path, host, true); err != nil {
			return err
		}
		_, err = fmt.Fprintf(a.out, "Refreshed OAuth token for %s.\n", host)
		return err
	case "auth switch", "auth logout":
		err := updateAuthStore(path, func(store *authStore) error {
			if store.Spaces[host].token() == "" {
				return fmt.Errorf("no credentials for %s", host)
			}
			if name == "auth switch" {
				store.Active = host
			} else {
				delete(store.Spaces, host)
				if store.Active == host {
					store.Active = ""
					if hosts := store.hosts(); len(hosts) > 0 {
						store.Active = hosts[0]
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		if name == "auth switch" {
			_, err = fmt.Fprintf(a.out, "Switched active space to %s.\n", host)
		} else {
			_, err = fmt.Fprintf(a.out, "Logged out of %s.\n", host)
		}
		return err
	}
	return fmt.Errorf("unknown auth command %q", name)
}

func (a authSession) login(ctx context.Context, path, host, method string, withToken bool) error {
	if method == "" {
		method = "api-key"
	}
	if method != "api-key" && method != "oauth" {
		return errors.New("--method must be api-key or oauth")
	}
	if method == "oauth" && withToken {
		return errors.New("--with-token requires --method api-key")
	}
	reader := bufio.NewReader(a.in)
	if host == "" {
		host = a.env("BACKLOG_SPACE")
		if host == "" {
			if withToken {
				return errors.New("--with-token requires --space or BACKLOG_SPACE")
			}
			fmt.Fprint(a.out, "Backlog space hostname: ")
			line, err := reader.ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			host = line
		}
		var err error
		host, err = authHost(host)
		if err != nil {
			return err
		}
	}
	var c credential
	var err error
	if method == "oauth" {
		c, err = a.oauthLogin(ctx, host)
	} else {
		c.APIKey, err = a.readKey(reader, withToken)
	}
	if err != nil {
		return err
	}
	user, err := a.verify(ctx, host, c)
	if err != nil {
		return err
	}
	if err := updateAuthStore(path, func(store *authStore) error {
		store.Spaces[host] = c
		if store.Active == "" {
			store.Active = host
		}
		return nil
	}); err != nil {
		return err
	}
	_, err = fmt.Fprintf(a.out, "Logged in to %s as %s (%s).\n", host, user.Name, user.UserID)
	return err
}

func (a authSession) readKey(reader io.Reader, withToken bool) (string, error) {
	var data []byte
	var err error
	if withToken {
		data, err = io.ReadAll(io.LimitReader(reader, 16385))
	} else if file, ok := a.in.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		fmt.Fprint(a.out, "Backlog API key: ")
		data, err = term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(a.out)
	} else {
		return "", errors.New("use --with-token to read the API key from standard input")
	}
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(string(data))
	if key == "" || len(data) > 16384 {
		return "", errors.New("expected a Backlog API key on standard input")
	}
	return key, nil
}

func (a authSession) verify(ctx context.Context, host string, c credential) (backlog.User, error) {
	client, err := backlog.NewClient(a.config(host, c))
	if err == nil {
		user, err := client.GetMyself(ctx)
		if err == nil {
			return user, nil
		}
	}
	return backlog.User{}, fmt.Errorf("could not verify Backlog credentials for %s", host)
}

func (a authSession) status(ctx context.Context, store authStore, host string, showToken bool) error {
	hosts := store.hosts()
	if host != "" {
		hosts = nil
		if store.Spaces[host].token() != "" {
			hosts = []string{host}
		}
	}
	if len(hosts) == 0 {
		_, err := fmt.Fprintln(a.out, "No saved credentials. Run backlog-cli auth login.")
		return err
	}
	for _, host := range hosts {
		c := store.Spaces[host]
		label, method := host, "api-key"
		if c.APIKey == "" {
			method = "oauth"
		}
		if host == store.Active {
			label += " (default)"
		}
		status := "authentication failed"
		if user, err := a.verify(ctx, host, c); err == nil {
			status = fmt.Sprintf("authenticated as %s (%s)", user.Name, user.UserID)
		}
		if showToken {
			status += "\n  Token: " + c.token()
		}
		if _, err := fmt.Fprintf(a.out, "%s [%s]: %s\n", label, method, status); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (a authSession) selectSpace(store authStore) (string, error) {
	hosts := store.hosts()
	switch len(hosts) {
	case 0:
		return "", errors.New("no saved credentials: run backlog-cli auth login")
	case 1:
		return hosts[0], nil
	}
	for i, host := range hosts {
		fmt.Fprintf(a.out, "%d. %s\n", i+1, host)
	}
	fmt.Fprint(a.out, "Select space: ")
	line, err := bufio.NewReader(a.in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	choice, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || choice < 1 || choice > len(hosts) {
		return "", errors.New("select a space by number or pass --space")
	}
	return hosts[choice-1], nil
}

type authStore struct {
	Active string                `json:"active,omitempty"`
	Spaces map[string]credential `json:"spaces"`
}

func (s authStore) hosts() []string {
	hosts := make([]string, 0, len(s.Spaces))
	for host := range s.Spaces {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	return hosts
}
