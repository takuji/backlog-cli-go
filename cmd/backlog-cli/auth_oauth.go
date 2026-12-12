package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	backlog "github.com/takuji/backlog-api-client-go"
)

func (c credential) expiring() bool {
	return c.AccessToken != "" && !c.ExpiresAt.IsZero() && time.Until(c.ExpiresAt) <= 30*time.Second
}

func (c *credential) setToken(token backlog.AccessToken) error {
	if token.AccessToken == "" {
		return errors.New("Backlog returned no OAuth access token")
	}
	c.AccessToken = token.AccessToken
	if token.RefreshToken != "" {
		c.RefreshToken = token.RefreshToken
	}
	c.ExpiresAt = time.Time{}
	if token.ExpiresIn > 0 {
		c.ExpiresAt = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	}
	return nil
}

func (a authSession) oauth(host string, c credential) (*backlog.OAuth2, error) {
	return backlog.NewOAuth2(a.config(host, c), backlog.OAuth2Credentials{
		ClientID: c.ClientID, ClientSecret: c.ClientSecret,
	})
}

func (a authSession) refresh(ctx context.Context, path, host string, force bool) (credential, error) {
	var c credential
	err := updateAuthStore(path, func(store *authStore) error {
		c = store.Spaces[host]
		if c.AccessToken == "" {
			return errors.New("token refresh requires a saved OAuth login")
		}
		if !force && !c.expiring() {
			return nil
		}
		if c.RefreshToken == "" || c.ClientID == "" || c.ClientSecret == "" {
			return errors.New("OAuth refresh credentials are missing: run backlog-cli auth login --method oauth")
		}
		oauth, err := a.oauth(host, c)
		if err != nil {
			return err
		}
		token, err := oauth.RefreshAccessToken(ctx, c.RefreshToken)
		if err != nil {
			return fmt.Errorf("could not refresh the OAuth token for %s: run backlog-cli auth login --method oauth", host)
		}
		if err := c.setToken(token); err != nil {
			return err
		}
		store.Spaces[host] = c
		return nil
	})
	return c, err
}

func (a authSession) oauthLogin(ctx context.Context, host string) (credential, error) {
	c := credential{
		ClientID:     a.env("BACKLOG_OAUTH_CLIENT_ID"),
		ClientSecret: a.env("BACKLOG_OAUTH_CLIENT_SECRET"),
	}
	if c.ClientID == "" || c.ClientSecret == "" {
		return credential{}, errors.New("set BACKLOG_OAUTH_CLIENT_ID and BACKLOG_OAUTH_CLIENT_SECRET")
	}
	port := "5033"
	if value := a.env("BACKLOG_OAUTH_PORT"); value != "" {
		number, err := strconv.Atoi(value)
		if err != nil || number < 1 || number > 65535 {
			return credential{}, errors.New("BACKLOG_OAUTH_PORT must be a port between 1 and 65535")
		}
		port = strconv.Itoa(number)
	}
	oauth, err := a.oauth(host, c)
	if err != nil {
		return credential{}, err
	}
	redirect := "http://localhost:" + port + "/callback"
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return credential{}, err
	}
	state := hex.EncodeToString(random[:])
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	code, err := a.waitForOAuth(ctx, port, state, oauth.GetAuthorizationURL(redirect, state))
	if err != nil {
		return credential{}, err
	}
	token, err := oauth.GetAccessToken(ctx, code, redirect)
	if err != nil {
		return credential{}, fmt.Errorf("could not exchange the OAuth authorization code for %s", host)
	}
	if err := c.setToken(token); err != nil {
		return credential{}, err
	}
	return c, nil
}

type oauthCallback struct {
	code string
	err  error
}

func oauthCallbackHandler(state string, result chan<- oauthCallback) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		query := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Invalid OAuth state", http.StatusBadRequest)
			return
		}
		callback := oauthCallback{code: query.Get("code")}
		if query.Get("error") != "" || callback.code == "" {
			callback.err = errors.New("Backlog OAuth authorization was denied or returned no code")
			http.Error(w, "Authorization did not complete. Return to backlog-cli.", http.StatusBadRequest)
		} else {
			fmt.Fprintln(w, "Authorization received. You can return to backlog-cli.")
		}
		select {
		case result <- callback:
		default:
		}
	})
	return mux
}

func (a authSession) waitForOAuth(ctx context.Context, port, state, authorizationURL string) (string, error) {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return "", fmt.Errorf("start OAuth callback server: %w", err)
	}
	result := make(chan oauthCallback, 1)
	server := &http.Server{Handler: oauthCallbackHandler(state, result), ReadHeaderTimeout: 5 * time.Second}
	defer server.Close()
	defer listener.Close()
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()

	fmt.Fprintf(a.out, "Authorize backlog-cli in your browser:\n%s\n", authorizationURL)
	// The URL above is also available when automatic browser opening fails.
	go func() { _ = openBrowser(ctx, authorizationURL) }()
	select {
	case callback := <-result:
		shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		server.Shutdown(shutdown)
		return callback.code, callback.err
	case err := <-serverErr:
		return "", err
	case <-ctx.Done():
		return "", fmt.Errorf("waiting for OAuth authorization: %w", ctx.Err())
	}
}

func openBrowser(ctx context.Context, target string) error {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.CommandContext(ctx, "open", target)
	case "windows":
		command = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", target)
	default:
		command = exec.CommandContext(ctx, "xdg-open", target)
	}
	return command.Run()
}
