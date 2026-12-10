package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func sampleRegistration() Registration {
	return Registration{Version: "1.8.0", BuildID: "build-one", Platform: "android", Track: "production"}
}

func TestRegistrationBodyUsesTheWireLimits(t *testing.T) {
	good := sampleRegistration()
	good.Version = strings.Repeat("é", 128)
	good.CommitTo = strings.Repeat("<", 128)
	body, err := good.body()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte(strings.Repeat("<", 128))) {
		t.Error("expected literal printable commit evidence")
	}
	var wire map[string]string
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatal(err)
	}
	if len(wire) != 5 || wire["version"] != good.Version || wire["commit_to"] != good.CommitTo {
		t.Errorf("unexpected field set")
	}
	for _, name := range []string{"version", "build_id", "platform", "track"} {
		t.Run(name, func(t *testing.T) {
			input := sampleRegistration()
			switch name {
			case "version":
				input.Version = ""
			case "build_id":
				input.BuildID = ""
			case "platform":
				input.Platform = ""
			case "track":
				input.Track = ""
			}
			if _, err := input.body(); err == nil {
				t.Error("missing required field was accepted")
			}
		})
	}
}

func TestRegistrationRetriesTransportFailureWithTheSameBody(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var bodies [][]byte
		transport := transportFunc(func(req *http.Request) (*http.Response, error) {
			body, err := io.ReadAll(req.Body)
			if err != nil {
				return nil, err
			}
			bodies = append(bodies, body)
			if len(bodies) == 1 {
				return nil, io.ErrUnexpectedEOF
			}
			return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(`{"change_id":"chg-one","application_event_id":"evt-one"}`)), Header: make(http.Header)}, nil
		})
		c := Client{BaseURL: "https://example.invalid", Key: "fixture", HTTP: &http.Client{Transport: transport}}
		receipt, err := c.Register(context.Background(), sampleRegistration())
		if err != nil || receipt.ChangeID != "chg-one" || receipt.ApplicationEventID != "evt-one" || len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) {
			t.Fatalf("receipt %+v, calls %d, err %v", receipt, len(bodies), err)
		}
	})
}

func TestRegistrationTimeoutStopsBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var hits int
		transport := transportFunc(func(*http.Request) (*http.Response, error) {
			hits++
			return &http.Response{StatusCode: 503, Body: http.NoBody, Header: make(http.Header)}, nil
		})
		c := Client{BaseURL: "https://example.invalid", Key: "fixture", HTTP: &http.Client{Transport: transport}}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		_, err := c.Register(ctx, sampleRegistration())
		if !errors.Is(err, context.DeadlineExceeded) || hits != 1 {
			t.Fatalf("calls %d, error %v", hits, err)
		}
	})
}

func TestRegistrationRejectsAnOversizedReceipt(t *testing.T) {
	var hits int
	transport := transportFunc(func(*http.Request) (*http.Response, error) {
		hits++
		body := `{"change_id":"` + strings.Repeat("x", 65<<10) + `","application_event_id":"evt-one"}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	c := Client{BaseURL: "https://example.invalid", Key: "fixture", HTTP: &http.Client{Transport: transport}}
	_, err := c.Register(context.Background(), sampleRegistration())
	if err == nil || hits != 1 {
		t.Fatalf("calls %d, error %v", hits, err)
	}
}
