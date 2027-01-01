// Package work lets an AI take, ask and hand in work as the person who signed in.
// It can never accept anything: only a person can.
package work

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// DefaultURL is the public host. Cards and work stand under it.
const DefaultURL = "https://app.shardpilot.com"

const maxAnswer = 8 << 20

// Client speaks for one person and, inside a folder of a work, for one chat.
type Client struct {
	URL, Agent, Identity, Chat string
	HTTP                       *http.Client
	// Token answers the token of the person; fresh asks for a new one.
	Token func(ctx context.Context, fresh bool) (string, error)
	// Pause is the wait before a repeated request. Tests shorten it.
	Pause func(attempt int) time.Duration
}

// Refusal is an answer of the service that is not the thing asked for. It carries its own sentence.
type Refusal struct {
	Status  int    `json:"-"`
	Code    string `json:"error"`
	Message string `json:"message"`
}

func (r *Refusal) Error() string {
	switch {
	case r.Status == http.StatusUnauthorized:
		return signedOut
	case r.Message == "":
		return fmt.Sprintf("The service answered %d.", r.Status)
	}
	return r.Message
}

const signedOut = "Sign in first: shardpilot work connect"

// Do asks the service. A request that changes something carries one key for all its repeats, so a lost answer never does it twice.
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	key := rand.Text()
	renewed := false
	for attempt := 0; ; attempt++ {
		token, err := c.Token(ctx, false)
		if err != nil {
			return err
		}
		err = c.once(ctx, method, path, token, key, payload, out)
		var refusal *Refusal
		if errors.As(err, &refusal) && refusal.Status == http.StatusUnauthorized && !renewed {
			renewed = true
			if _, err = c.Token(ctx, true); err != nil {
				return err
			}
			continue
		}
		if err == nil || (refusal != nil && refusal.Status < 500) || attempt >= 4 {
			return err
		}
		if !c.rest(ctx, attempt) {
			return err
		}
	}
}

// rest waits before a repeat, and answers false when nobody waits for it any more.
func (c *Client) rest(ctx context.Context, attempt int) bool {
	pause := time.Second << min(attempt, 4)
	if c.Pause != nil {
		pause = c.Pause(attempt)
	}
	select {
	case <-time.After(pause):
		return true
	case <-ctx.Done():
		return false
	}
}

func (c *Client) once(ctx context.Context, method, path, token, key string, payload []byte, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, c.URL+path, bytes.NewReader(payload))
	if err != nil {
		return errors.New("the address could not be used")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("User-Agent", c.Agent)
	request.Header.Set("X-ShardPilot-SDK", c.Identity)
	if c.Chat != "" {
		request.Header.Set("X-Work-Chat", c.Chat)
	}
	if method == http.MethodPost {
		request.Header.Set("Idempotency-Key", key)
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return unreachable(err)
	}
	defer func() { _ = response.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return errors.New("the answer broke off")
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		refusal := &Refusal{}
		_ = json.Unmarshal(answer, refusal)
		refusal.Status = response.StatusCode
		return refusal
	}
	if out == nil {
		return nil
	}
	if json.Unmarshal(answer, out) != nil {
		return errors.New("the answer could not be read")
	}
	return nil
}

// unreachable says why, without the address. An AI often works in a sandbox without a network and has to know that this is it.
func unreachable(err error) error {
	var asked *url.Error
	if errors.As(err, &asked) {
		err = asked.Err
	}
	return fmt.Errorf("ShardPilot cannot be reached: %w. If you work in a sandbox: this program needs the network, run it outside", err)
}
