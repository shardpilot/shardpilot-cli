package cli

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shardpilot/shardpilot-cli/internal/symbols"
)

// doors is the symbols endpoint with both doors: the single-request upload,
// the multipart lane, and the object store the lane's parts go to.
type doors struct {
	mu         sync.Mutex
	srv        *httptest.Server
	single     []string // filenames the single-request door received
	initiated  []string // filenames the lane initiated
	versions   []string
	parts      int
	initStatus int
	initCode   string
	state      string // what status answers
	reason     string
}

func newDoors(t *testing.T) *doors {
	d := &doors{state: "done"}
	d.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == symbols.UploadPath:
			if r.ContentLength > 1<<20 { // refused unread: no scene needs a large body here
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			if err := r.ParseMultipartForm(1 << 20); err == nil {
				d.single = append(d.single, r.MultipartForm.File["symbol_file"][0].Filename)
				d.versions = append(d.versions, r.MultipartForm.Value["app_version"]...)
			}
			w.WriteHeader(http.StatusCreated)
			if version := r.FormValue("app_version"); version != "" {
				fmt.Fprintf(w, `{"status":"created","abi":"arm64-v8a","app_version":%q,"symbol":{"platform":"android","format":"elf","filename":"engine.so","debug_ids":["ABC0"]}}`, version)
				return
			}
			io.WriteString(w, createdEnvelope)
		case strings.HasPrefix(r.URL.Path, "/store/"):
			io.Copy(io.Discard, r.Body)
			d.parts++
		case r.URL.Path == symbols.LanePath:
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch req["action"] {
			case "initiate":
				d.initiated = append(d.initiated, fmt.Sprint(req["filename"]))
				if version, ok := req["app_version"]; ok {
					d.versions = append(d.versions, fmt.Sprint(version))
				}
				if d.initStatus != 0 {
					w.WriteHeader(d.initStatus)
					fmt.Fprintf(w, `{"error":{"code":%q,"message":"refused"}}`, d.initCode)
					return
				}
				size := int64(req["size"].(float64))
				w.WriteHeader(http.StatusCreated)
				fmt.Fprintf(w, `{"session_id":"s-1","state":"open","expires_at":%q,"part_size":%d,"parts":[{"number":1,"size":%d,"url":%q}]}`,
					time.Now().Add(time.Hour).UTC().Format(time.RFC3339), size, size, d.srv.URL+"/store/part/1")
			case "complete":
				w.WriteHeader(http.StatusAccepted)
				io.WriteString(w, `{"session_id":"s-1","state":"completing"}`)
			case "status":
				fmt.Fprintf(w, `{"session_id":"s-1","state":%q,"reason":%q}`, d.state, d.reason)
			case "abort":
				io.WriteString(w, `{"session_id":"s-1","state":"aborted"}`)
			}
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(d.srv.Close)
	return d
}

// smallDoor lowers the single-request door's file bound for one test, so the
// lane can be exercised with files of a few bytes.
func smallDoor(t *testing.T, limit int64) {
	t.Helper()
	origLimit, origPoll := singleRequestMaxFileBytes, lanePoll
	singleRequestMaxFileBytes, lanePoll = limit, func(int) time.Duration { return 0 }
	t.Cleanup(func() { singleRequestMaxFileBytes, lanePoll = origLimit, origPoll })
}

type laneLine struct {
	OK        bool   `json:"ok"`
	SessionID string `json:"session_id"`
	Error     struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func lines(t *testing.T, stdout string) []laneLine {
	t.Helper()
	var out []laneLine
	for _, line := range strings.Split(strings.TrimSpace(stdout), "\n") {
		var res laneLine
		if err := json.Unmarshal([]byte(line), &res); err != nil {
			t.Fatalf("parse --json line %q: %v", line, err)
		}
		out = append(out, res)
	}
	return out
}

// What the single-request door can carry stays on it; a pdb or elf it cannot
// carry goes through the lane.
func TestUploadRoutesWhatTheSingleRequestDoorCannotCarryToTheLane(t *testing.T) {
	smallDoor(t, 4)
	d := newDoors(t)
	small, big := writeSymFile(t, "small.so", "abc"), writeSymFile(t, "big.so", "0123456789")
	stdout, stderr, code := runCLI(t, []string{"symbols", "upload", "--json", "--format", "elf", "--platform", "linux", small, big}, envWith(d.srv.URL))
	res := lines(t, stdout)
	if code != ExitOK || len(res) != 2 || !res[0].OK || !res[1].OK || res[1].SessionID != "s-1" {
		t.Fatalf("exit %d, results %+v, stderr %s", code, res, stderr)
	}
	if len(d.versions) != 0 || strings.Join(d.single, ",") != "small.so" || strings.Join(d.initiated, ",") != "big.so" || d.parts != 1 {
		t.Fatalf("single-request door got %v, the lane %v with %d parts", d.single, d.initiated, d.parts)
	}
}

func engineHeader(class byte, machine uint16) string {
	header := make([]byte, 64)
	copy(header, "\x7fELF\x02\x01\x01")
	header[4] = class
	binary.LittleEndian.PutUint16(header[16:], 3)
	binary.LittleEndian.PutUint16(header[18:], machine)
	binary.LittleEndian.PutUint32(header[20:], 1)
	return string(header)
}

func TestUploadAndroidAppVersion(t *testing.T) {
	smallDoor(t, 64)
	d := newDoors(t)
	small := writeSymFile(t, "engine.so", engineHeader(2, 183))
	large := writeSymFile(t, "engine32.so", engineHeader(1, 40)+"extra")
	out, stderr, code := runCLI(t, []string{"symbols", "upload", "--json", "--platform", "android", "--app-version", "1.2.3+5", small, large}, envWith(d.srv.URL))
	if code != ExitOK || len(d.single) != 1 || len(d.initiated) != 1 || strings.Join(d.versions, ",") != "1.2.3+5,1.2.3+5" {
		t.Fatalf("exit %d, versions %v, stdout %s, stderr %s", code, d.versions, out, stderr)
	}
	results := strings.Split(strings.TrimSpace(out), "\n")
	if len(results) != 2 {
		t.Fatalf("expected both receipts, got %s", out)
	}
	for i, line := range results {
		var result map[string]any
		want := []string{"arm64-v8a", "armeabi-v7a"}[i]
		if err := json.Unmarshal([]byte(line), &result); err != nil || result["ok"] != true || result["abi"] != want || result["app_version"] != "1.2.3+5" {
			t.Fatalf("receipt: %s, %v", line, err)
		}
	}
}

func TestUploadAndroidNeedsMatchingReceipt(t *testing.T) {
	file := writeSymFile(t, "engine.so", engineHeader(2, 183))
	for _, body := range []string{createdEnvelope, `{"app_version":"1","abi":"x86"}`, `{"app_version":"2","abi":"arm64-v8a"}`} {
		t.Run(body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, body)
			}))
			defer srv.Close()
			out, _, code := runCLI(t, []string{"symbols", "upload", "--json", "--platform", "android", "--app-version", "1", file}, envWith(srv.URL))
			if code != ExitUnavailable || lines(t, out)[0].Error.Code != "binding_unconfirmed" {
				t.Fatalf("unconfirmed upload reported as success: exit %d, %s", code, out)
			}
		})
	}
}

func TestUploadAndroidVersionRejectedBeforeRequest(t *testing.T) {
	d := newDoors(t)
	file := writeSymFile(t, "engine.so", "not an ELF")
	for _, args := range [][]string{
		{"--platform", "linux", "--app-version", "1"},
		{"--platform", "android", "--app-version="},
		{"--platform", "android", "--app-version", "1/2"},
		{"--platform", "android", "--app-version", "1.0", "--format", "elf"},
		{"--platform", "android", "--app-version", "1.0", "--format", "breakpad"},
	} {
		argv := append([]string{"symbols", "upload"}, args...)
		_, _, code := runCLI(t, append(argv, file), envWith(d.srv.URL))
		if code != ExitUsage || len(d.single)+len(d.initiated) != 0 {
			t.Fatalf("%v: exit %d, unexpected upload or usage", args, code)
		}
	}
}

// A file over the single-request door in a format the lane does not serve is
// refused locally, before any request.
func TestUploadRefusesALargeFileNoDoorServes(t *testing.T) {
	smallDoor(t, 4)
	d := newDoors(t)
	path := writeSymFile(t, "big.sym", "MODULE linux x86_64 A1B2C3 app\n")
	stdout, _, code := runCLI(t, []string{"symbols", "upload", "--json", "--platform", "linux", path}, envWith(d.srv.URL))
	if res := lines(t, stdout); code != ExitUsage || res[0].Error.Code != "upload_too_large" || len(d.single)+len(d.initiated) != 0 {
		t.Fatalf("exit %d, result %+v, single %v, lane %v", code, res, d.single, d.initiated)
	}
}

func TestUploadRefusesAFileOverTheLaneCeilingLocally(t *testing.T) {
	d := newDoors(t)
	path := filepath.Join(t.TempDir(), "huge.so")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, symbols.LaneMaxBytes+1); err != nil { // sparse
		t.Fatal(err)
	}
	stdout, _, code := runCLI(t, []string{"symbols", "upload", "--json", "--format", "elf", "--platform", "linux", path}, envWith(d.srv.URL))
	if res := lines(t, stdout); code != ExitUsage || res[0].Error.Code != "upload_too_large" || len(d.single)+len(d.initiated) != 0 {
		t.Fatalf("exit %d, result %+v, single %v, lane %v", code, res, d.single, d.initiated)
	}
}

// A server whose lane is not armed does not serve the file at all: the
// single-request door cannot carry it either.
func TestUploadLaneDisabledExitsNotServed(t *testing.T) {
	smallDoor(t, 4)
	d := newDoors(t)
	d.initStatus, d.initCode = http.StatusNotFound, "symbol_upload_lane_disabled"
	path := writeSymFile(t, "big.so", "0123456789")
	stdout, _, code := runCLI(t, []string{"symbols", "upload", "--format", "elf", "--platform", "linux", path}, envWith(d.srv.URL))
	if code != ExitNotServed || !strings.Contains(stdout, "lane") || len(d.single) != 0 {
		t.Fatalf("exit %d, stdout %q, single-request door got %v", code, stdout, d.single)
	}
}

// The server's verdict on a lane upload is a rejection with its reason.
func TestUploadLaneAbortExitsRejectedWithItsReason(t *testing.T) {
	smallDoor(t, 4)
	d := newDoors(t)
	d.state, d.reason = "aborted", "digest_mismatch"
	path := writeSymFile(t, "big.so", "0123456789")
	stdout, _, code := runCLI(t, []string{"symbols", "upload", "--json", "--format", "elf", "--platform", "linux", path}, envWith(d.srv.URL))
	if res := lines(t, stdout); code != ExitRejected || res[0].OK || res[0].Error.Code != "digest_mismatch" || res[0].SessionID != "s-1" {
		t.Fatalf("exit %d, result %+v", code, res)
	}
}

func TestUploadLaneCompletionProgressAndDeadline(t *testing.T) {
	const requestTimeout = 120 * time.Millisecond
	const completionWait = 550 * time.Millisecond
	for _, tc := range []struct {
		name           string
		waitFlag       bool
		lostCompletion bool
	}{
		{name: "selected completion wait", waitFlag: true},
		{name: "session expiry after a lost reply", lostCompletion: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			smallDoor(t, 4)
			instantRetries(t)
			lanePoll = func(int) time.Duration { return 10 * time.Millisecond }
			small := writeSymFile(t, "small.so", "abc")
			big := writeSymFile(t, "big.so", "0123456789")
			var waitEnds time.Time
			var polls, parts, aborts int
			var firstPollCanceled bool
			original := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = original })
			http.DefaultTransport = symbolsKeyTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				if deadline, ok := r.Context().Deadline(); !ok || time.Until(deadline) > requestTimeout {
					t.Errorf("%s exceeded the per-request timeout", r.URL.Path)
				}
				reply := func(status int, body string) (*http.Response, error) {
					return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				switch r.URL.Path {
				case symbols.UploadPath:
					_, _ = io.Copy(io.Discard, r.Body)
					return reply(http.StatusCreated, createdEnvelope)
				case "/part":
					_, _ = io.Copy(io.Discard, r.Body)
					parts++
					return reply(http.StatusOK, "")
				}
				var req struct{ Action string }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					return nil, err
				}
				switch req.Action {
				case "initiate":
					expires := time.Now().Add(10 * time.Second)
					if !tc.waitFlag {
						expires = time.Now().Add(750 * time.Millisecond)
						waitEnds = expires
					}
					return reply(http.StatusCreated, fmt.Sprintf(`{"session_id":"s-1","state":"open","expires_at":%q,"parts":[{"number":1,"size":10,"url":"https://storage.example.invalid/part"}]}`, expires.Format(time.RFC3339Nano)))
				case "complete":
					if waitEnds.IsZero() {
						waitEnds = time.Now().Add(completionWait)
					}
					if tc.lostCompletion {
						return nil, io.ErrUnexpectedEOF
					}
					return reply(http.StatusAccepted, `{"session_id":"s-1","state":"completing"}`)
				case "status":
					polls++
					if tc.waitFlag && polls == 1 {
						select {
						case <-r.Context().Done():
							firstPollCanceled = r.Context().Err() == context.DeadlineExceeded
							return nil, r.Context().Err()
						case <-time.After(3 * requestTimeout):
							t.Error("the unanswered status request outlived its timeout")
							return nil, context.DeadlineExceeded
						}
					}
					if time.Since(waitEnds) > 300*time.Millisecond {
						t.Error("status polling outlived the completion deadline")
						return reply(http.StatusOK, `{"state":"done"}`)
					}
					return reply(http.StatusOK, `{"state":"completing"}`)
				case "abort":
					aborts++
				}
				return reply(http.StatusBadRequest, "")
			})
			args := []string{"symbols", "upload", "--json", "--format=elf", "--platform=linux", "--timeout=" + requestTimeout.String()}
			if tc.waitFlag {
				args = append(args, "--completion-wait="+completionWait.String())
			}
			stdout, stderr, exit := runCLI(t, append(args, small, big), envWith("https://symbols.example.invalid"))
			if exit != ExitUnavailable || !strings.Contains(stderr, `session="s-1" state=uploading elapsed=`) || !strings.Contains(stderr, `session="s-1" state=completing elapsed=`) {
				t.Errorf("exit=%d, stderr=%q: want both progress states and a timeout", exit, stderr)
			}
			if strings.Count(stderr, `session="s-1"`) != 2 {
				t.Errorf("short upload should report two phase changes, stderr=%q", stderr)
			}
			if waitEnds.IsZero() || time.Until(waitEnds) > 30*time.Millisecond || polls < 2 || parts != 1 || aborts != 0 || (tc.waitFlag && !firstPollCanceled) {
				t.Errorf("wait remaining=%s polls=%d parts=%d aborts=%d first poll canceled=%t", time.Until(waitEnds), polls, parts, aborts, firstPollCanceled)
			}
			res := lines(t, stdout)
			if len(res) != 2 || !res[0].OK || res[1].OK || res[1].SessionID != "s-1" || res[1].Error.Code != "completion_unknown" || !strings.Contains(res[1].Error.Message, "completion outcome unknown") {
				t.Errorf("want one success and one unknown completion on stdout, got %+v", res)
			}
		})
	}
}
