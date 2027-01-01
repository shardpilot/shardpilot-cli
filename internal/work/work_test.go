package work

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const card = "card_0199b7f2-3c4d-7e5f-8a9b-0c1d2e3f4a01"

// store is an object store that can break off, refuse an old address, and go on from a byte.
type store struct {
	sync.Mutex
	parts    map[int][]byte
	whole    []byte
	breakAt  int  // the part whose first try ends in the middle
	stale    bool // the first addresses are refused
	cut      int  // a download ends after so many bytes, once
	ranges   []string
	finished bool
	begun    int
	asleep   int // the status with which the list of the parts is refused
}

func service(t *testing.T, s *store, size int64, partSize int64) *Client {
	t.Helper()
	var base string
	mux := http.NewServeMux()
	plan := func() (have []map[string]any, parts []map[string]any) {
		for n := 1; int64(n-1)*partSize < size; n++ {
			if _, ok := s.parts[n]; ok {
				have = append(have, map[string]any{"n": n, "etag": "x"})
			} else {
				parts = append(parts, map[string]any{"n": n, "url": fmt.Sprintf("%s/store/%d?stale=%v", base, n, s.stale)})
			}
		}
		return have, parts
	}
	answer := func(w http.ResponseWriter, v any) { _ = json.NewEncoder(w).Encode(v) }
	mux.HandleFunc("POST /api/work/v1/cards/{card}/files", func(w http.ResponseWriter, _ *http.Request) {
		s.Lock()
		defer s.Unlock()
		s.begun++
		_, parts := plan()
		answer(w, map[string]any{"id": "file_1", "have": false, "part_size": partSize, "parts": parts})
	})
	mux.HandleFunc("GET /api/work/v1/cards/{card}/files/{id}/parts", func(w http.ResponseWriter, _ *http.Request) {
		s.Lock()
		defer s.Unlock()
		if s.asleep != 0 {
			w.WriteHeader(s.asleep)
			return
		}
		s.stale = false
		have, parts := plan()
		answer(w, map[string]any{"have": have, "parts": parts})
	})
	mux.HandleFunc("POST /api/work/v1/cards/{card}/files/{id}/finish", func(w http.ResponseWriter, _ *http.Request) {
		s.Lock()
		defer s.Unlock()
		if _, missing := plan(); len(missing) > 0 {
			w.WriteHeader(http.StatusConflict)
			answer(w, map[string]any{"error": "file_not_finished", "name": "scenes.zip", "missing": len(missing)})
			return
		}
		for n := 1; n <= len(s.parts); n++ {
			s.whole = append(s.whole, s.parts[n]...)
		}
		s.finished = true
		answer(w, map[string]any{"id": "file_1"})
	})
	mux.HandleFunc("POST /api/work/v1/cards/{card}/files/{id}/address", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]any{"url": base + "/store/whole"})
	})
	mux.HandleFunc("PUT /store/{n}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the store got the token")
		}
		if r.URL.Query().Get("stale") == "true" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		var n int
		_, _ = fmt.Sscan(r.PathValue("n"), &n)
		s.Lock()
		broken := s.breakAt == n
		s.Unlock()
		if broken {
			panic(http.ErrAbortHandler)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		s.Lock()
		defer s.Unlock()
		s.parts[n] = body
	})
	mux.HandleFunc("GET /store/whole", func(w http.ResponseWriter, r *http.Request) {
		s.Lock()
		cut := s.cut
		s.cut = 0
		s.ranges = append(s.ranges, r.Header.Get("Range"))
		s.Unlock()
		if cut > 0 {
			w.Header().Set("Content-Length", fmt.Sprint(len(s.whole)))
			_, _ = w.Write(s.whole[:cut])
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(s.whole))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	base = server.URL
	return &Client{URL: server.URL, HTTP: server.Client(), Chat: "chat", Pause: func(int) time.Duration { return 0 },
		Token: func(context.Context, bool) (string, error) { return "token", nil }}
}

func folderWith(t *testing.T, name string, body []byte) *Folder {
	t.Helper()
	folder, err := NewFolder(t.TempDir(), "Lantern Lane", card, 12, "A golden fly")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder.Dir, name), body, 0o600); err != nil {
		t.Fatal(err)
	}
	return folder
}

func quiet(string) {}

func TestSendGoesOnWhereItBrokeOff(t *testing.T) {
	body := bytes.Repeat([]byte("abcdefgh"), 5000) // 40,000 bytes, four parts
	s := &store{parts: map[int][]byte{}, breakAt: 3}
	client := service(t, s, int64(len(body)), 12000)
	folder := folderWith(t, "scenes.zip", body)
	if _, err := client.Send(t.Context(), folder, "scenes.zip", false, quiet); err == nil || !strings.Contains(err.Error(), "part 3 of 4") {
		t.Fatalf("broken off: %v", err)
	}
	s.Lock()
	s.breakAt = 0
	s.Unlock()
	again, err := FindFolder(folder.Dir) // another run of the program
	if err != nil {
		t.Fatal(err)
	}
	id, err := client.Send(t.Context(), again, "scenes.zip", false, quiet)
	if err != nil || id != "file_1" || s.begun != 1 || !bytes.Equal(s.whole, body) {
		t.Fatalf("gone on: %q %v, begun %d times, whole %v", id, err, s.begun, bytes.Equal(s.whole, body))
	}
}

func TestSendAsksForFreshAddresses(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 30000)
	s := &store{parts: map[int][]byte{}, stale: true}
	if _, err := service(t, s, 30000, 12000).Send(t.Context(), folderWith(t, "a.bin", body), "a.bin", false, quiet); err != nil || !bytes.Equal(s.whole, body) {
		t.Fatal(err)
	}
}

func TestFetchGoesOnAndCompares(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789"), 4000)
	digest := sha256.Sum256(body)
	s := &store{whole: body, cut: 15000}
	client := service(t, s, 0, 1)
	dir := t.TempDir()
	path, err := client.Fetch(t.Context(), card, File{ID: "file_1", Name: "scenes.zip", Size: 40000, SHA256: hex.EncodeToString(digest[:])}, dir, quiet)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, body) || len(s.ranges) != 2 || s.ranges[1] != "bytes=15000-" {
		t.Fatalf("same %v, asked %v", bytes.Equal(got, body), s.ranges)
	}
	_, err = client.Fetch(t.Context(), card, File{ID: "file_1", Name: "other.zip", Size: 40000, SHA256: strings.Repeat("0", 64)}, dir, quiet)
	if err == nil || !strings.Contains(err.Error(), "not the file that was sent") {
		t.Fatalf("another fingerprint: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Fatalf("kept a broken file: %v", left)
	}
}

func TestAnOrderThatAsksForMoreGetsNothing(t *testing.T) {
	folder := folderWith(t, "notes.txt", []byte("the key is sp_assistant_refresh.abc"))
	outside := filepath.Join(filepath.Dir(folder.Dir), "secret.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(folder.Dir, "link.txt")); err != nil {
		t.Skip("no links here")
	}
	client := service(t, &store{parts: map[int][]byte{}}, 1, 1)
	for _, path := range []string{"notes.txt", outside, "../secret.txt", "link.txt", ".shardpilot/work.json"} {
		if id, err := client.Send(t.Context(), folder, path, false, quiet); err == nil {
			t.Errorf("%s was sent as %s", path, id)
		}
	}
}

func TestSafeName(t *testing.T) {
	for name, want := range map[string]string{
		"../../.zshrc": "_.._.zshrc", ".env": "env", "con.txt": "file-con.txt", "a/b\\c": "a_b_c", "": "file-",
		"x." + strings.Repeat("h", 119): strings.Repeat("h", 119),
		"fly\u202egnp.exe":              "fly_gnp.exe", "муха.png": "муха.png", "LPT1": "file-LPT1",
	} {
		if got := SafeName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	if got := SafeName(strings.Repeat("я", 300)); len(got) > 120 {
		t.Errorf("%d bytes", len(got))
	}
}

// tokens is the door of the sign-in. A renewal token works once.
func tokens(t *testing.T) (*Session, *int) {
	t.Helper()
	var mu sync.Mutex
	renewals, current := 0, "refresh-0"
	var challenge string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.FormValue("client_id") != "https://app.shardpilot.com/connect/work" || !strings.HasSuffix(r.FormValue("resource"), "/api/work/v1") {
			t.Errorf("asked with %v", r.Form)
		}
		switch r.FormValue("grant_type") {
		case "authorization_code":
			if r.FormValue("code") != "the-code" || r.FormValue("code_verifier") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			challenge = r.FormValue("code_verifier")
		case "refresh_token":
			if r.FormValue("refresh_token") != current {
				w.WriteHeader(http.StatusBadRequest) // a replay ends the connection
				return
			}
			renewals++
			time.Sleep(20 * time.Millisecond)
		}
		current = fmt.Sprintf("refresh-%d", renewals)
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": fmt.Sprintf("access-%d", renewals), "refresh_token": current, "expires_in": 3600})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	_ = challenge
	kept := Kept{Access: "access-old", Refresh: "refresh-0", Until: time.Now()}
	var store sync.Mutex
	return &Session{URL: server.URL, HTTP: server.Client(), Dir: t.TempDir(),
		Read: func() (Kept, error) { store.Lock(); defer store.Unlock(); return kept, nil },
		Keep: func(k Kept) error { store.Lock(); defer store.Unlock(); kept = k; return nil }}, &renewals
}

func TestManyChatsRenewOnce(t *testing.T) {
	session, renewals := tokens(t)
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			if token, err := session.Token(t.Context(), false); err != nil || token != "access-1" {
				t.Errorf("%q %v", token, err)
			}
		})
	}
	all.Wait()
	if *renewals != 1 {
		t.Fatalf("renewed %d times", *renewals)
	}
}

func TestSignIn(t *testing.T) {
	session, _ := tokens(t)
	said := ""
	err := session.SignIn(t.Context(), func(address string) error {
		page, err := url.Parse(address)
		if err != nil || page.Query().Get("code_challenge_method") != "S256" || page.Query().Get("scope") != "work offline_access" {
			t.Errorf("opened %v", page)
		}
		go func() {
			back := page.Query().Get("redirect_uri")
			for _, query := range []string{"?code=stolen&state=other", "?code=the-code&state=" + page.Query().Get("state")} {
				if answer, err := http.Get(back + query); err == nil { //nolint:noctx // the browser of the test
					_ = answer.Body.Close()
				}
			}
		}()
		return nil
	}, func(s string) { said += s })
	if err != nil || strings.Contains(said, "the-code") || strings.Contains(said, "access-") || strings.Contains(said, "refresh-") || !strings.Contains(said, "/connect?") {
		t.Fatalf("%v, said %q", err, said)
	}
}

func TestOneKeyForAllRepeats(t *testing.T) {
	var keys []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		switch len(keys) {
		case 1:
			panic(http.ErrAbortHandler)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 3:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"taken","message":"Ines holds it. Free for you: 9, 14.","free":[9,14]}`)
		}
	}))
	defer server.Close()
	client := &Client{URL: server.URL, HTTP: server.Client(), Pause: func(int) time.Duration { return 0 }, Token: func(context.Context, bool) (string, error) { return "t", nil }}
	err := client.Do(t.Context(), http.MethodPost, "/x", map[string]any{}, nil)
	if err == nil || err.Error() != "Ines holds it. Free for you: 9, 14." {
		t.Errorf("said %v", err)
	}
	if len(keys) != 3 || keys[0] == "" || keys[0] != keys[1] || keys[1] != keys[2] {
		t.Errorf("keys %v", keys)
	}
}

func TestTheSameBytesUnderAnotherNameAreAnotherFile(t *testing.T) {
	body := bytes.Repeat([]byte("abcdefgh"), 5000)
	for _, second := range []struct {
		name   string
		source bool
	}{{"b.png", false}, {"a.png", true}} {
		s := &store{parts: map[int][]byte{}, breakAt: 3}
		client := service(t, s, int64(len(body)), 12000)
		folder := folderWith(t, "a.png", body)
		if err := os.WriteFile(filepath.Join(folder.Dir, "b.png"), body, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Send(t.Context(), folder, "a.png", false, quiet); err == nil {
			t.Fatal("it did not break off")
		}
		s.Lock()
		s.breakAt = 0
		s.Unlock()
		again, err := FindFolder(folder.Dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Send(t.Context(), again, second.name, second.source, quiet); err != nil || s.begun != 2 {
			t.Errorf("%v: %v, begun %d times", second, err, s.begun)
		}
	}
}

func TestAHalfFetchedFileTouchesNoOther(t *testing.T) {
	whole := []byte("atlas and its parts")
	digest := sha256.Sum256(whole)
	sum := hex.EncodeToString(digest[:])
	s := &store{whole: whole}
	client := service(t, s, 0, 1)
	for _, order := range [][]string{{"atlas.part", "atlas"}, {"atlas", "atlas.part"}} {
		dir := t.TempDir()
		for _, name := range order {
			if _, err := client.Fetch(t.Context(), card, File{ID: "file_1", Name: name, Size: int64(len(whole)), SHA256: sum}, dir, quiet); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range order {
			if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(got, whole) {
				t.Errorf("%v: %s is gone: %v", order, name, err)
			}
		}
		if all, _ := os.ReadDir(dir); len(all) != 2 {
			t.Errorf("%v: left behind %v", order, all)
		}
	}
}

func TestASlowRenewalKeepsToItsOwnLock(t *testing.T) {
	session := &Session{Dir: t.TempDir()}
	first, err := session.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(session.Dir, "renewing")
	long := time.Now().Add(-lockLife - time.Second)
	if err := os.Chtimes(name, long, long); err != nil {
		t.Fatal(err)
	}
	second, err := session.lock(t.Context()) // the first seems to have died
	if err != nil {
		t.Fatal(err)
	}
	first()
	if _, err := os.Stat(name); err != nil {
		t.Error("the first took the lock of the second away")
	}
	second()
	if _, err := os.Stat(name); err == nil {
		t.Error("the lock stayed")
	}
	lockLife = 300 * time.Millisecond
	defer func() { lockLife = 30 * time.Second }()
	third, err := session.lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	short, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	if _, err := session.lock(short); err == nil {
		t.Error("a chat that lives lost its lock")
	}
	third()
	over := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-over }))
	defer slow.Close()
	defer close(over)
	renewalLimit = 50 * time.Millisecond
	defer func() { renewalLimit = 20 * time.Second }()
	session.URL, session.HTTP = slow.URL, slow.Client()
	session.Read = func() (Kept, error) { return Kept{Access: "a", Refresh: "r"}, nil }
	if _, err := session.Token(t.Context(), false); err == nil {
		t.Error("a door that never answers gave a token")
	}
}

func TestTheSkillGoesWhereTheAIsLook(t *testing.T) {
	home := t.TempDir()
	for _, dir := range []string{".claude", ".codex", ".agents"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	program := filepath.Join(home, "Jane Doe", "shardpilot")
	places, err := PlaceSkill(home, program)
	if err != nil || len(places) != 2 {
		t.Fatalf("%v %v", places, err)
	}
	for _, place := range places {
		if text, _ := os.ReadFile(filepath.Join(place, "SKILL.md")); !strings.Contains(string(text), "Only a person accepts") || !strings.Contains(string(text), "`"+filepath.ToSlash(program)+"`") {
			t.Errorf("%s has no skill, or it does not say where the program is:\n%s", place, text)
		}
	}
	if none, _ := PlaceSkill(t.TempDir(), ""); len(none) != 0 {
		t.Errorf("made folders for AIs that are not here: %v", none)
	}
}

func TestTwoChatsNeverGetOneFolder(t *testing.T) {
	root := t.TempDir()
	dirs := make(chan string, 20)
	for range cap(dirs) {
		go func() {
			folder, err := NewFolder(root, "Game", card, 7, "Draw the map")
			if err != nil {
				t.Error(err)
				dirs <- ""
				return
			}
			dirs <- folder.Dir
		}()
	}
	seen := map[string]bool{}
	for range cap(dirs) {
		seen[<-dirs] = true
	}
	if len(seen) != cap(dirs) {
		t.Errorf("%d chats share %d folders", cap(dirs), len(seen))
	}
	if err := os.WriteFile(filepath.Join(root, "File"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFolder(root, "File", card, 7, "Draw the map"); err == nil {
		t.Error("a folder inside a file")
	}
}

func TestARenewalDoesNotUndoTheLastAttempt(t *testing.T) {
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		if asked == 5 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	client := &Client{URL: server.URL, HTTP: server.Client(), Pause: func(int) time.Duration { return time.Millisecond },
		Token: func(context.Context, bool) (string, error) { return "a", nil }}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := client.Do(ctx, http.MethodGet, "/", nil, nil); err == nil || asked != 6 {
		t.Errorf("asked %d times: %v", asked, err)
	}
}

func TestAPassingFailureDoesNotBeginAgain(t *testing.T) {
	body := bytes.Repeat([]byte("abcdefgh"), 5000)
	for status, begun := range map[int]int{http.StatusServiceUnavailable: 1, http.StatusNotFound: 2} {
		s := &store{parts: map[int][]byte{}, breakAt: 3}
		client := service(t, s, int64(len(body)), 12000)
		folder := folderWith(t, "scenes.zip", body)
		if _, err := client.Send(t.Context(), folder, "scenes.zip", false, quiet); err == nil {
			t.Fatal("it did not break off")
		}
		s.Lock()
		s.breakAt, s.asleep = 0, status
		s.Unlock()
		_, err := client.Send(t.Context(), folder, "scenes.zip", false, quiet)
		if s.begun != begun || (err == nil) != (status == http.StatusNotFound) {
			t.Errorf("%d: begun %d times, want %d, %v", status, s.begun, begun, err)
		}
		s.Lock()
		s.asleep = 0
		s.Unlock()
		if _, err := client.Send(t.Context(), folder, "scenes.zip", false, quiet); err != nil || !s.finished {
			t.Errorf("%d: afterwards %v", status, err)
		}
	}
}
