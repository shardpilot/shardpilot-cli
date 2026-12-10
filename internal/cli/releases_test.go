package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

var validReleaseFlags = []string{"--version", "1.8.0", "--build-id", "1234", "--platform", "android", "--track", "production"}

func runRegistration(t *testing.T, vars map[string]string, flags ...string) (int, string, string) {
	t.Helper()
	var out, diagnostics bytes.Buffer
	exit := Run(append([]string{"releases", "register"}, flags...), func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok
	}, &out, &diagnostics)
	return exit, out.String(), diagnostics.String()
}

func TestReleaseRegisterRetriesTheSameScopedRequest(t *testing.T) {
	var hits atomic.Int32
	var original []byte
	key := "fixture-release-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/cp/v1/releases" || r.URL.RawQuery != "" {
			t.Errorf("unexpected release route: %s %s", r.Method, r.URL)
		}
		version := resolveVersion()
		identity, _ := sdkIdentityForVersion(version)
		if r.Header.Get("Authorization") != "Bearer "+key || r.Header.Get("Content-Type") != "application/json" ||
			r.Header.Get("X-ShardPilot-SDK") != identity || r.UserAgent() != "shardpilot-cli/"+version {
			t.Error("missing release authorization, content type or CLI identity")
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		got := map[string]string{}
		want := map[string]string{"version": "1.8.0", "build_id": "1234", "platform": "android", "track": "production", "commit_from": "abc", "commit_to": "def"}
		if err := json.Unmarshal(body, &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("registration fields: %v, %v", got, err)
		}
		if hits.Add(1) == 1 {
			original = body
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if !bytes.Equal(original, body) {
			t.Error("retry changed registration bytes")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"change_id":"chg-one","application_event_id":"evt-one"}`)
	}))
	defer srv.Close()
	flags := append([]string{"--json", "--url", srv.URL + "/", "--commit-from", "abc", "--commit-to", "def"}, validReleaseFlags...)
	code, out, diag := runRegistration(t, map[string]string{envReleaseURL: "https://example.invalid", envReleaseKey: key}, flags...)
	if code != ExitOK || out != "{\"change_id\":\"chg-one\",\"application_event_id\":\"evt-one\"}\n" || diag != "" || hits.Load() != 2 {
		t.Fatalf("exit %d, stdout %q, stderr %q, requests %d", code, out, diag, hits.Load())
	}
}

func TestReleaseHelpDoesNotPrintEnvironmentValues(t *testing.T) {
	vars := map[string]string{envReleaseURL: "https://custom.example.invalid", envReleaseKey: "fixture-release-key"}
	code, _, help := runRegistration(t, vars, "--help")
	if code != ExitOK || !strings.Contains(help, envReleaseURL) || strings.Contains(help, vars[envReleaseURL]) || strings.Contains(help, vars[envReleaseKey]) {
		t.Error("help must describe the environment variables by name")
	}
}

func TestReleaseRegisterResponseHandling(t *testing.T) {
	tests := []struct {
		name         string
		status, exit int
		body, text   string
	}{
		{"created", 201, ExitOK, `{"change_id":"chg-a","application_event_id":"evt-a"}`, "change_id=chg-a application_event_id=evt-a"},
		{"validation", 400, ExitRejected, `{"error":"invalid_release"}`, "400"},
		{"unauthorized", 401, ExitRejected, `{"error":"untrusted fixture response"}`, "401"},
		{"wrong scope", 403, ExitRejected, `{"error":"scope_denied"}`, "403"},
		{"disabled", 404, ExitNotServed, "", "does not serve POST"},
		{"evidence conflict", 409, ExitRejected, `{"error":"release_evidence_conflict","stored_commit_to":"first"}`, "release_evidence_conflict"},
		{"project frozen", 409, ExitRejected, `{"error":"project_frozen"}`, "project_frozen"},
		{"rate limited", 429, ExitRejected, `{"error":"rate_limited"}`, "retry after 7 seconds"},
		{"redirect", 307, ExitNotServed, "", "307"},
		{"partial receipt", 200, ExitUnavailable, `{"change_id":"chg-a"}`, "invalid release receipt"},
		{"unexpected success", 202, ExitUnavailable, "", "202"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				body, _ := io.ReadAll(r.Body)
				if strings.Contains(string(body), "commit_") {
					t.Error("optional commit evidence should be omitted")
				}
				if tc.status == 429 {
					w.Header().Set("Retry-After", "7")
				}
				if tc.status == 307 {
					w.Header().Set("Location", "/redirect-target")
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			code, out, diag := runRegistration(t, map[string]string{envReleaseURL: srv.URL, envReleaseKey: "fixture-release-key"}, validReleaseFlags...)
			if code != tc.exit || hits.Load() != 1 || !strings.Contains(out+diag, tc.text) {
				t.Fatalf("exit %d, requests %d, stdout %q, stderr %q", code, hits.Load(), out, diag)
			}
			if code != ExitOK && out != "" {
				t.Fatalf("unsuccessful registration wrote stdout: %q", out)
			}
			if strings.Contains(diag, "untrusted fixture response") || strings.Contains(diag, "fixture-release-key") {
				t.Fatal("diagnostics included private input or unstructured response text")
			}
		})
	}
}

func TestReleaseRegisterValidatesInputsBeforeSending(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()
	vars := map[string]string{envReleaseURL: srv.URL, envReleaseKey: "fixture-release-key"}
	for _, flags := range [][]string{
		{}, {"--help"}, {"--key", "invalid"}, {"--timeout", "0s"}, {"--url", "http://example.invalid"},
		{"--url", srv.URL + "/another/path"}, {"--url", srv.URL + "?q=one"}, {"--track", ""}, {"--commit-to", " trailing "},
		{"--platform", strings.Repeat("é", 129)}, {"--build-id", "a\nb"}, {"--version", string([]byte{0xff})},
	} {
		input := append(append([]string{}, validReleaseFlags...), flags...)
		if len(flags) == 0 {
			input = nil
		}
		code, _, _ := runRegistration(t, vars, input...)
		want := ExitUsage
		if len(flags) == 1 && flags[0] == "--help" {
			want = ExitOK
		}
		if code != want {
			t.Errorf("flags %q: exit %d, want %d", flags, code, want)
		}
	}
	code, _, _ := runRegistration(t, map[string]string{envReleaseURL: srv.URL, envSymbolsKey: "fixture-symbols-only"}, validReleaseFlags...)
	if code != ExitUsage || hits.Load() != 0 {
		t.Errorf("invalid input or unrelated credential made a request: %d, %d", code, hits.Load())
	}
}

func TestReleaseRegisterRetriesAreBounded(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1); w.WriteHeader(503) }))
	defer srv.Close()
	vars := map[string]string{envReleaseURL: srv.URL, envReleaseKey: "fixture-release-key"}
	code, out, diag := runRegistration(t, vars, validReleaseFlags...)
	if code != ExitUnavailable || out != "" || !strings.Contains(diag, strconv.Itoa(http.StatusServiceUnavailable)) || hits.Load() != 4 {
		t.Fatalf("exit %d, requests %d, stderr %q", code, hits.Load(), diag)
	}
}
