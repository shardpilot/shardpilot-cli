package cli

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shardpilot/shardpilot-cli/internal/standard"
)

const (
	checkKey   = "spak_test-key"
	checkToken = "a-short-lived-token"
	checkOpen  = `{"data":{"generated_at":"2026-12-23T17:00:00Z","open":3,"lines":[
{"part":"game","state":"arrived","optional":false,"last_at":"2026-12-23T16:59:50Z"},
{"part":"progressions","state":"arrived","optional":true,"last_at":"2026-12-23T16:00:00Z","problems":[{"what":"refused","event_name":"progression_end","field":"props.result","reason":"schema_validation_failed","times":12},{"what":"no_end","event_name":"progression_end"}]},
{"part":"tutorial","state":"missing","optional":true},
{"part":"screens","state":"missing","optional":false},
{"part":"resources","state":"own_name","optional":true,"own_names":[{"event_name":"coins_spent","instead":"economy_tx"}]},
{"part":"features","state":"arrived","optional":true,"last_at":"2026-12-20T17:00:00Z","problems":[]},
{"part":"purchases","state":"not_applicable","optional":true}]}}`
	checkAsks = `{"data":{"generated_at":"2026-12-23T17:00:00Z","open":0,"lines":[
{"part":"game","state":"arrived","optional":false,"last_at":"2026-12-23T16:59:50Z"},
{"part":"tutorial","state":"missing","optional":true}]}}`
	// The service left out how many lines are open: the lines themselves say it.
	checkTodo = `{"data":{"generated_at":"2026-12-23T17:00:00Z","lines":[{"part":"screens","state":"missing"}]}}`
	checkDone = `{"data":{"generated_at":"2026-12-23T17:00:00Z","open":0,"lines":[{"part":"game","state":"arrived","optional":false,"last_at":"2026-12-23T16:59:50Z"}]}}`
)

// checkServer is the analytics API as the public address has it: the reads are behind a path, and a key is exchanged at the root alone.
// Behind the path the exchange asks for a token first, so it refuses every key.
func checkServer(t *testing.T, exchange, read int, answer string) (*httptest.Server, *[]string) {
	t.Helper()
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/auth/api-key/exchange" && r.Header.Get("X-Api-Key") == checkKey && r.Header.Get("Authorization") == "":
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(exchange)
			if exchange == http.StatusOK {
				w.Write([]byte(`{"data":{"token":"` + checkToken + `","expires_at":"2026-12-23T18:00:00Z"}}`))
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/analytics/v1/analytics/query/game-standard" && r.Header.Get("Authorization") == "Bearer "+checkToken && r.Header.Get("X-Api-Key") == "":
			w.WriteHeader(read)
			w.Write([]byte(answer))
		case r.URL.Path == "/api/analytics/v1/auth/api-key/exchange":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(server.Close)
	return server, &asked
}

func runCheckWith(t *testing.T, url, key string, args ...string) (code int, out, errs string) {
	t.Helper()
	var stdout, stderr strings.Builder
	env := map[string]string{envAnalyticsKey: key, envAnalyticsURL: url + "/api/analytics/"}
	code = Run(append([]string{"check"}, args...), func(name string) (string, bool) { value, ok := env[name]; return value, ok }, &stdout, &stderr)
	for _, secret := range []string{checkKey, checkToken} {
		if strings.Contains(stdout.String()+stderr.String(), secret) {
			t.Errorf("a credential is printed: %s %s", stdout.String(), stderr.String())
		}
	}
	return code, stdout.String(), stderr.String()
}

var checkScope = []string{"--workspace", "studio", "--app", "cafe", "--environment", "develop"}

func TestCheck(t *testing.T) {
	server, asked := checkServer(t, http.StatusOK, http.StatusOK, checkOpen)
	code, out, errs := runCheckWith(t, server.URL, checkKey, append(checkScope, "--none", "purchases,accounts")...)
	if code != ExitOpen || errs != "" {
		t.Fatalf("exit %d, %s", code, errs)
	}
	if got := (*asked)[1]; got != "GET /api/analytics/v1/analytics/query/game-standard?app_id=cafe&environment_id=develop&none=purchases%2Caccounts&workspace_id=studio" {
		t.Errorf("asked %s", got)
	}
	code, out, _ = runCheckWith(t, server.URL, checkKey, append(checkScope, "--json")...)
	if code != ExitOpen || !strings.HasPrefix(out, `{"generated_at"`) || strings.Contains(out, "TO DO") {
		t.Errorf("exit %d, %s", code, out)
	}
	done, _ := checkServer(t, http.StatusOK, http.StatusOK, checkDone)
	if code, out, _ = runCheckWith(t, done.URL, checkKey, checkScope...); code != ExitOK || !strings.HasPrefix(out, "Nothing to do.\n") {
		t.Errorf("exit %d, %s", code, out)
	}
	// Nothing arrives for the tutorial and nobody said that the game has none: that is not the end.
	for _, unfinished := range []string{checkAsks, checkTodo} {
		server, _ := checkServer(t, http.StatusOK, http.StatusOK, unfinished)
		for _, format := range [][]string{nil, {"--json"}} {
			if code, out, _ = runCheckWith(t, server.URL, checkKey, append(slices.Clone(checkScope), format...)...); code != ExitOpen || strings.Contains(out, "Nothing to do") {
				t.Errorf("%v: exit %d, %s", format, code, out)
			}
		}
	}
}

func TestCheckText(t *testing.T) {
	server, _ := checkServer(t, http.StatusOK, http.StatusOK, checkOpen)
	answer, _, err := standard.Client{BaseURL: server.URL + "/api/analytics", Key: checkKey, HTTP: newHTTPClient()}.Check(t.Context(), standard.Scope{Workspace: "studio", App: "cafe", Environment: "develop"})
	if err != nil {
		t.Fatal(err)
	}
	want := `To do: 2 of 7 lines. To answer: 2 of 7 lines.
  TO DO  progressions  progression_end is refused because of props.result (schema_validation_failed, 12 in 24 hours)
                       progression_end has not arrived
  TO DO  screens       missing: send app.screen_view
  ?      tutorial      missing: send tutorial_start, tutorial_step_complete and tutorial_complete
  ?      resources     coins_spent looks like this. If it is, send economy_tx instead. If not, name resources in --none
Does your game have the lines with "?"? Send them, or name them in --none.
  ok     game          last arrival just now
  ok     features      last arrival 3 days ago
  none   purchases     not in this game
`
	if got := checkText(answer); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	asks := standard.Answer{Lines: []standard.Line{{Part: "tutorial", State: "missing", Optional: true}}}
	if got := checkText(asks); !strings.HasPrefix(got, "To answer: 1 of 1 lines.\n  ?      tutorial ") {
		t.Errorf("got\n%s", got)
	}
	// A line and a problem that a later service adds.
	later := standard.Answer{GeneratedAt: answer.GeneratedAt, Lines: []standard.Line{{Part: "weather", State: "missing"}, {Part: "ads", State: "arrived", LastAt: "2026-12-23T16:30:00Z"},
		{Part: "purchases", State: "missing", Optional: true, Problems: []standard.Problem{{What: "refused", Event: "purchase", Reason: "source_mismatch", Times: 1}}}, {Part: "game", State: "arrived", Problems: []standard.Problem{{What: "too_loud", Event: "app.opened"}}}, {Part: "accounts", State: "paused"}, {Part: "crashes", State: "arrived"}}}
	if got := checkText(later); got != "To do: 4 of 6 lines.\n  TO DO  weather       missing: see the guide\n  TO DO  purchases     purchase is refused (source_mismatch, 1 in 24 hours)\n  TO DO  game          too_loud app.opened\n  TO DO  accounts      stands as \"paused\": update this command\n  ok     ads           last arrival 30 min ago\n  ok     crashes       arrived\n" {
		t.Errorf("got\n%s", got)
	}
}

// An event of the game's own is a guess for a line that a game may lack, and work for one that it has to send.
func TestCheckOwnNames(t *testing.T) {
	line := func(part, own, instead string, optional bool) string {
		_, rows, _ := strings.Cut(checkText(standard.Answer{Lines: []standard.Line{{Part: part, State: "own_name", Optional: optional, OwnNames: []standard.Own{{Event: own, Instead: instead}}}}}), "\n")
		row, _, _ := strings.Cut(rows, "\n")
		return row
	}
	for want, got := range map[string]string{
		"  ?      purchases     iap_grant may be a sale. If players pay real money for it, send purchase from your server. If not, name purchases in --none": line("purchases", "iap_grant", "purchase", true),
		"  TO DO  purchases     iap_grant looks like this: send purchase instead":                                                                            line("purchases", "iap_grant", "purchase", false),
		"  TO DO  screens       menu_shown looks like this: send app.screen_view instead":                                                                    line("screens", "menu_shown", "app.screen_view", false),
	} {
		if got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
	// It arrives, and an old name of it still comes as well.
	both := standard.Answer{Lines: []standard.Line{{Part: "resources", State: "arrived", Optional: true, OwnNames: []standard.Own{{Event: "coins_spent", Instead: "economy_tx"}}}}}
	if got := checkText(both); got != "Nothing to do.\n  ok     resources     arrived\n                       coins_spent looks like this: send economy_tx instead\n" {
		t.Errorf("got\n%s", got)
	}
	// Without the clock of the service the one of this machine has to do.
	recent := standard.Answer{Lines: []standard.Line{{Part: "game", State: "arrived", LastAt: time.Now().Add(-90 * time.Second).Format(time.RFC3339)}}}
	if got := checkText(recent); !strings.Contains(got, "last arrival 1 min ago") {
		t.Errorf("got\n%s", got)
	}
}

func TestCheckRefusals(t *testing.T) {
	refused := `{"error":{"code":"validation_error","message":"request validation failed","details":[{"field":"none","message":"none lists parts that the game does not have"}]}}`
	for name, scene := range map[string]struct {
		exchange, read int
		answer         string
		code           int
		says           string
	}{
		"a wrong key":             {http.StatusUnauthorized, 0, "", ExitRejected, "the key in SHARDPILOT_ANALYTICS_KEY is not accepted"},
		"another studio":          {http.StatusOK, http.StatusForbidden, `{"error":{"message":"forbidden"}}`, ExitRejected, "HTTP 403: forbidden"},
		"a part that nobody has":  {http.StatusOK, http.StatusBadRequest, refused, ExitRejected, "none lists parts that the game does not have"},
		"too often":               {http.StatusTooManyRequests, 0, "", ExitUnavailable, "HTTP 429"},
		"a service that is down":  {http.StatusOK, http.StatusServiceUnavailable, "<html>a proxy</html>", ExitUnavailable, "HTTP 503\n"},
		"a service without it":    {http.StatusOK, http.StatusNotFound, "", ExitNotServed, "does not serve /v1/analytics/query/game-standard"},
		"a redirect":              {http.StatusFound, 0, "", ExitNotServed, "check --url"},
		"an answer without lines": {http.StatusOK, http.StatusOK, `{"data":{"open":0,"lines":[]}}`, ExitUnavailable, "the answer has no lines"},
	} {
		server, _ := checkServer(t, scene.exchange, scene.read, scene.answer)
		if code, out, errs := runCheckWith(t, server.URL, checkKey, checkScope...); code != scene.code || out != "" || !strings.Contains(errs, scene.says) {
			t.Errorf("%s: exit %d, %q %q", name, code, out, errs)
		}
	}
	for name, args := range map[string][]string{
		"no app":           {"--workspace", "studio", "--environment", "develop"},
		"a word too much":  append([]string{"now"}, checkScope...),
		"no time":          append([]string{"--timeout", "0s"}, checkScope...),
		"plain http":       append([]string{"--url", "http://analytics.example.test"}, checkScope...),
		"a key in the url": append([]string{"--url", "https://key@analytics.example.test"}, checkScope...),
	} {
		if code, _, errs := runCheckWith(t, "https://analytics.example.test", checkKey, args...); code != ExitUsage || errs == "" {
			t.Errorf("%s: exit %d %q", name, code, errs)
		}
	}
	for _, key := range []string{"", "two keys", "a\nkey"} {
		if code, _, errs := runCheckWith(t, "https://analytics.example.test", key, checkScope...); code != ExitUsage || !strings.Contains(errs, "SHARDPILOT_ANALYTICS_KEY must hold one") {
			t.Errorf("key %q: exit %d %q", key, code, errs)
		}
	}
	if code, _, errs := runCheckWith(t, "", checkKey, "-h"); code != ExitOK || !strings.Contains(errs, "5 something to do") {
		t.Errorf("exit %d %q", code, errs)
	}
}
