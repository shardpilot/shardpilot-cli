package work

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A renewal ends long before another chat may take its lock for a dead one.
var renewalLimit, lockLife = 20 * time.Second, 30 * time.Second

const (
	clientID     = DefaultURL + "/connect/work" // the name of this program, the same wherever it asks
	resourcePath = "/api/work/v1"
	signInWait   = 10 * time.Minute
)

// Kept is what stays on this computer after a sign-in. Keep and Read put it where the system keeps secrets.
type Kept struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh"`
	Until   time.Time `json:"until"`
}

// Session signs a person in and renews it. Nothing of it is ever printed.
type Session struct {
	URL, Agent string
	HTTP       *http.Client
	Dir        string // for the lock between several chats
	Read       func() (Kept, error)
	Keep       func(Kept) error
}

// ErrSignedOut means that nobody is signed in on this computer.
var ErrSignedOut = errors.New(signedOut)

// Token answers a good token. Two chats that renew at once would end the connection, so one does it and the other reads.
func (s *Session) Token(ctx context.Context, fresh bool) (string, error) {
	kept, err := s.Read()
	if err != nil {
		return "", ErrSignedOut
	}
	if !fresh && time.Until(kept.Until) > time.Minute {
		return kept.Access, nil
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return "", err
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(ctx, renewalLimit)
	defer cancel()
	now, err := s.Read()
	if err != nil {
		return "", ErrSignedOut
	}
	if now.Access != kept.Access {
		return now.Access, nil
	}
	return s.trade(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {now.Refresh}})
}

func (s *Session) trade(ctx context.Context, form url.Values) (string, error) {
	form.Set("client_id", clientID)
	form.Set("resource", s.URL+resourcePath)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("the address could not be used")
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("User-Agent", s.Agent)
	response, err := s.HTTP.Do(request)
	if err != nil {
		return "", unreachable(err)
	}
	defer func() { _ = response.Body.Close() }()
	var tokens struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Seconds int    `json:"expires_in"`
	}
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	switch {
	case response.StatusCode == http.StatusBadRequest:
		return "", ErrSignedOut
	case response.StatusCode != http.StatusOK || json.Unmarshal(body, &tokens) != nil || tokens.Access == "" || tokens.Refresh == "":
		return "", errors.New("the sign-in does not answer. Try again in a minute")
	}
	kept := Kept{tokens.Access, tokens.Refresh, time.Now().Add(time.Duration(tokens.Seconds) * time.Second)}
	if err := s.Keep(kept); err != nil {
		return "", fmt.Errorf("the sign-in could not be kept: %w", err)
	}
	return kept.Access, nil
}

// lock is a file that only one chat can make. It stays fresh while its chat lives, also while the key chain asks the person; the lock of a
// chat that died is free after half a minute. Nobody removes the lock of another.
func (s *Session) lock(ctx context.Context) (func(), error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	name, own := filepath.Join(s.Dir, "renewing"), rand.Text()
	for {
		file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, err = file.WriteString(own)
			released, beat := make(chan struct{}), time.NewTicker(lockLife/3)
			go func() {
				defer beat.Stop()
				for {
					select {
					case now := <-beat.C:
						_ = os.Chtimes(name, now, now)
					case <-released:
						return
					}
				}
			}()
			return func() {
				close(released)
				if now, err := os.ReadFile(name); err == nil && string(now) == own { // #nosec G304 -- our own file
					_ = os.Remove(name)
				}
			}, errors.Join(err, file.Close())
		}
		if info, statErr := os.Stat(name); statErr == nil && time.Since(info.ModTime()) > lockLife {
			_ = os.Remove(name)
			continue
		}
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// SignIn opens the page in the browser, or only says its address when open is nil, and waits for the person's yes.
func (s *Session) SignIn(ctx context.Context, open func(address string) error, say func(string)) error {
	ctx, cancel := context.WithTimeout(ctx, signInWait)
	defer cancel()
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return err
	}
	verifier, state := rand.Text()+rand.Text(), rand.Text()
	digest := sha256.Sum256([]byte(verifier))
	back := fmt.Sprintf("http://%s/callback", listener.Addr())
	page := s.URL + "/connect?" + url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {back}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "code_challenge_method": {"S256"},
		"scope": {"work offline_access"}, "resource": {s.URL + resourcePath},
	}.Encode()
	codes := make(chan string, 1)
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != "/callback" || query.Get("state") != state {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ShardPilot: you can close this page and go back to your AI.\n")
		select {
		case codes <- query.Get("code"):
		default:
		}
	})}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	if open == nil || open(page) != nil {
		say("Open this page in your browser, sign in there and press yes:\n" + page +
			"\nIs that browser on another computer? After the yes it shows a page that it cannot reach. Copy the address of that page and run here: curl \"the address\"")
	} else {
		say("A page has opened in your browser. Sign in there and press yes. Is it not there? This is its address:\n" + page)
	}
	select {
	case code := <-codes:
		if code == "" {
			return errors.New("the page said no")
		}
		_, err := s.trade(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {back}, "code_verifier": {verifier}})
		return err
	case <-ctx.Done():
		return errors.New("nobody said yes on the page for ten minutes")
	}
}
