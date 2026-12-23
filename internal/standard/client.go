// Package standard asks ShardPilot which events of the standard a game sends.
package standard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	// exchangePath is served at the root of the host alone, also when the reads are behind a path of it.
	exchangePath = "/v1/auth/api-key/exchange"
	// Path is the read behind the check. The Console and the MCP server ask the same one.
	Path        = "/v1/analytics/query/game-standard"
	maxResponse = 1 << 20
)

// Scope is one environment of a game, and the parts that the game does not have.
type Scope struct {
	Workspace, App, Environment string
	None                        string
}

// Answer says how every line of the standard stands.
type Answer struct {
	GeneratedAt string `json:"generated_at"`
	Lines       []Line `json:"lines"`
}

// Line is one thing that is the same in every game.
type Line struct {
	Part     string    `json:"part"`
	State    string    `json:"state"`
	Optional bool      `json:"optional"`
	LastAt   string    `json:"last_at,omitempty"`
	Problems []Problem `json:"problems,omitempty"`
	OwnNames []Own     `json:"own_names,omitempty"`
}

// Problem is something to repair in a line.
type Problem struct {
	What   string `json:"what"`
	Event  string `json:"event_name"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
	Times  int64  `json:"times"`
}

// Own is an event of the game's own that looks like the line, and the event to send instead.
type Own struct {
	Event   string `json:"event_name"`
	Instead string `json:"instead"`
}

// StatusError is an answer that is not 200. Body is what the service said, and it holds no credential.
type StatusError struct {
	Status int
	Path   string
	Body   string
}

func (e *StatusError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("%s returned HTTP %d", e.Path, e.Status)
	}
	return fmt.Sprintf("%s returned HTTP %d: %s", e.Path, e.Status, e.Body)
}

// Client holds the key of a studio. Neither the key nor the token made from it is in any error.
type Client struct {
	BaseURL, Key, UserAgent, SDKIdentity string
	HTTP                                 *http.Client
}

// Check trades the key for a token that lives for an hour, and asks. raw is the answer as it came.
func (c Client) Check(ctx context.Context, scope Scope) (answer Answer, raw json.RawMessage, err error) {
	var exchange struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	base, err := url.Parse(c.BaseURL)
	if err != nil {
		return answer, nil, errors.New("invalid endpoint")
	}
	body, err := c.do(ctx, http.MethodPost, base.Scheme+"://"+base.Host, exchangePath, "X-Api-Key", c.Key)
	if err != nil {
		return answer, nil, err
	}
	if json.Unmarshal(body, &exchange) != nil || exchange.Data.Token == "" {
		return answer, nil, errors.New("the exchange of the key gave no token")
	}
	query := url.Values{"workspace_id": {scope.Workspace}, "app_id": {scope.App}, "environment_id": {scope.Environment}}
	if scope.None != "" {
		query.Set("none", scope.None)
	}
	body, err = c.do(ctx, http.MethodGet, c.BaseURL, Path+"?"+query.Encode(), "Authorization", "Bearer "+exchange.Data.Token)
	if err != nil {
		return answer, nil, err
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &envelope) != nil || json.Unmarshal(envelope.Data, &answer) != nil || len(answer.Lines) == 0 {
		return answer, nil, errors.New("the answer has no lines")
	}
	return answer, envelope.Data, nil
}

func (c Client) do(ctx context.Context, method, base, path, header, credential string) ([]byte, error) {
	name, _, _ := strings.Cut(path, "?")
	request, err := http.NewRequestWithContext(ctx, method, base+path, nil)
	if err != nil {
		return nil, errors.New("invalid endpoint")
	}
	request.Header.Set(header, credential)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", c.UserAgent)
	request.Header.Set("X-ShardPilot-SDK", c.SDKIdentity)
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, fmt.Errorf("call %s: %w", name, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if response.StatusCode != http.StatusOK {
		return nil, &StatusError{Status: response.StatusCode, Path: name, Body: reason(body)}
	}
	if err != nil || len(body) > maxResponse {
		return nil, fmt.Errorf("%s: the answer could not be read", name)
	}
	return body, nil
}

// reason is the message of the service, without any other text that a proxy may have put there.
func reason(body []byte) string {
	var refusal struct {
		Error struct {
			Message string `json:"message"`
			Details []struct {
				Message string `json:"message"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &refusal) != nil {
		return ""
	}
	if len(refusal.Error.Details) > 0 && refusal.Error.Details[0].Message != "" {
		return refusal.Error.Details[0].Message
	}
	return refusal.Error.Message
}
