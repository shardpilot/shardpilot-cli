//go:build !darwin && !windows

package work

import (
	"os"
	"path/filepath"
)

// Without a key ring that every system has, the sign-in lies in a file that only this user can read.
func keeper(dir string) (func() ([]byte, error), func([]byte) error) {
	name := filepath.Join(dir, "signed-in")
	return func() ([]byte, error) { return os.ReadFile(name) }, // #nosec G304 -- our own file
		func(body []byte) error { return writeWhole(name, body) }
}
