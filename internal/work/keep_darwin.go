package work

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os/exec"
	"strings"
)

// The key chain of macOS. The secret goes through stdin, so it never stands in the list of processes.
const keychain = "/usr/bin/security"

func keeper(string) (func() ([]byte, error), func([]byte) error) {
	read := func() ([]byte, error) {
		out, err := exec.Command(keychain, "find-generic-password", "-s", "ShardPilot Work", "-a", "person", "-w").Output()
		if err != nil {
			return nil, errors.New("nothing kept")
		}
		return base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(out)))
	}
	keep := func(body []byte) error {
		command := exec.Command(keychain, "-i")
		command.Stdin = strings.NewReader("add-generic-password -U -s \"ShardPilot Work\" -a person -w " + base64.RawURLEncoding.EncodeToString(body) + "\n")
		if command.Run() != nil {
			return errors.New("the key chain refused it")
		}
		if back, err := read(); err != nil || !bytes.Equal(back, body) {
			return errors.New("the key chain did not keep it")
		}
		return nil
	}
	return read, keep
}
