package work

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
)

// NewSession is the sign-in of the person who uses this computer.
func NewSession(url, agent string, client *http.Client) (*Session, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(config, "shardpilot")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Session{URL: url, Agent: agent, HTTP: client, Dir: dir}
	read, keep := keeper(dir)
	s.Read = func() (kept Kept, err error) {
		body, err := read()
		if err != nil {
			return kept, err
		}
		return kept, json.Unmarshal(body, &kept)
	}
	s.Keep = func(kept Kept) error {
		body, err := json.Marshal(kept)
		if err != nil {
			return err
		}
		return keep(body)
	}
	return s, nil
}

func writeWhole(name string, body []byte) error {
	if err := os.WriteFile(name+".new", body, 0o600); err != nil {
		return err
	}
	return os.Rename(name+".new", name)
}
