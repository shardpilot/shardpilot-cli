// Package releases registers CI builds with the ShardPilot API.
package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const Path = "/api/cp/v1/releases"

type Registration struct {
	Version    string `json:"version"`
	BuildID    string `json:"build_id"`
	Platform   string `json:"platform"`
	Track      string `json:"track"`
	CommitFrom string `json:"commit_from,omitempty"`
	CommitTo   string `json:"commit_to,omitempty"`
}

func (r Registration) body() ([]byte, error) {
	for _, field := range []struct {
		name, value string
		required    bool
	}{
		{"version", r.Version, true}, {"build-id", r.BuildID, true},
		{"platform", r.Platform, true}, {"track", r.Track, true},
		{"commit-from", r.CommitFrom, false}, {"commit-to", r.CommitTo, false},
	} {
		v := field.value
		if field.required && v == "" {
			return nil, fmt.Errorf("--%s is required", field.name)
		}
		if !utf8.ValidString(v) || utf8.RuneCountInString(v) > 128 || strings.TrimSpace(v) != v || strings.ContainsFunc(v, unicode.IsControl) {
			return nil, fmt.Errorf("--%s must be valid UTF-8, at most 128 characters, with no surrounding whitespace or control characters", field.name)
		}
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	body := bytes.TrimSuffix(b.Bytes(), []byte("\n"))
	if len(body) > 4096 {
		return nil, errors.New("registration JSON exceeds 4096 bytes")
	}
	return body, nil
}

type Receipt struct {
	ChangeID           string `json:"change_id"`
	ApplicationEventID string `json:"application_event_id"`
}

// StatusError exposes documented response codes without printing arbitrary response text.
type StatusError struct {
	Status     int
	Code       string
	RetryAfter int
}

func (e *StatusError) Error() string {
	msg := fmt.Sprintf("registration returned HTTP %d", e.Status)
	if e.Code != "" {
		msg += ": " + e.Code
	}
	if e.RetryAfter > 0 {
		msg += fmt.Sprintf(" (retry after %d seconds)", e.RetryAfter)
	}
	return msg
}

type InputError struct{ Err error }

func (e *InputError) Error() string { return e.Err.Error() }

type Client struct {
	BaseURL, Key, UserAgent, SDKIdentity string
	HTTP                                 *http.Client
}

// Register reuses the same JSON on every attempt. The service deduplicates this
// operation within the key's scope by version, build ID, platform and track.
func (c Client) Register(ctx context.Context, registration Registration) (Receipt, error) {
	body, err := registration.body()
	if err != nil {
		return Receipt{}, &InputError{Err: err}
	}
	const maxRetries = 3
	for attempt := 0; ; attempt++ {
		receipt, retry, err := c.attempt(ctx, body)
		if !retry || attempt == maxRetries || ctx.Err() != nil {
			return receipt, err
		}
		select {
		case <-ctx.Done():
			return Receipt{}, ctx.Err()
		case <-time.After((100 * time.Millisecond) << attempt):
		}
	}
}

func (c Client) attempt(ctx context.Context, body []byte) (Receipt, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+Path, bytes.NewReader(body))
	if err != nil {
		return Receipt{}, false, &InputError{Err: errors.New("invalid release endpoint")}
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("X-ShardPilot-SDK", c.SDKIdentity)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Receipt{}, true, err
	}
	defer resp.Body.Close()

	const maxResponse = 64 << 10
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		status := &StatusError{Status: resp.StatusCode}
		if resp.StatusCode == http.StatusTooManyRequests {
			if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
				status.RetryAfter = seconds
			}
		}
		var detail struct {
			Code string `json:"error"`
		}
		if readErr == nil && len(data) <= maxResponse && json.Unmarshal(data, &detail) == nil {
			switch detail.Code {
			case "release_evidence_conflict", "project_frozen", "invalid_release", "scope_denied", "rate_limited", "unavailable", "rate_limit_unavailable":
				status.Code = detail.Code
			}
		}
		return Receipt{}, resp.StatusCode >= 500 && resp.StatusCode < 600, status
	}
	if readErr != nil {
		var networkErr net.Error
		return Receipt{}, errors.Is(readErr, io.ErrUnexpectedEOF) || errors.As(readErr, &networkErr), fmt.Errorf("reading release receipt: %w", readErr)
	}
	var receipt Receipt
	if len(data) > maxResponse || json.Unmarshal(data, &receipt) != nil || receipt.ChangeID == "" || receipt.ApplicationEventID == "" {
		return Receipt{}, false, errors.New("invalid release receipt: expected change_id and application_event_id")
	}
	return receipt, false, nil
}
