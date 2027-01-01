package work

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const ownFolder = ".shardpilot"

// Folder is one work and one chat. The program knows by the folder who speaks.
type Folder struct {
	Dir       string           `json:"-"`
	Card      string           `json:"card"`
	Game      string           `json:"game"`
	Number    int              `json:"number"`
	Chat      string           `json:"chat"`
	BeganFrom string           `json:"began_from,omitempty"`
	FilesFrom string           `json:"files_from,omitempty"`
	Ready     bool             `json:"ready"` // everything that the work begins with is here
	After     int64            `json:"after"`
	Sending   map[string]Begun `json:"sending,omitempty"`
}

// Begun is a file that is on its way.
type Begun struct {
	ID       string `json:"id"`
	PartSize int64  `json:"part_size"`
}

// NewFolder makes the folder of a work that is about to be taken.
func NewFolder(root, game string, card string, number int, title string) (*Folder, error) {
	folder := &Folder{Card: card, Game: game, Number: number, Chat: rand.Text()}
	root = filepath.Join(root, SafeName(game))
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	name := SafeName(fmt.Sprintf("%d %s", number, title))
	folder.Dir = filepath.Join(root, name)
	err := os.Mkdir(folder.Dir, 0o700) // only one chat can make it
	for i := 2; errors.Is(err, os.ErrExist); i++ {
		folder.Dir = filepath.Join(root, fmt.Sprintf("%s (%d)", name, i))
		err = os.Mkdir(folder.Dir, 0o700)
	}
	if err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(folder.Dir, ownFolder), 0o700); err != nil {
		return nil, err
	}
	return folder, folder.Save()
}

// FindFolder looks from dir upwards.
func FindFolder(dir string) (*Folder, error) {
	for {
		body, err := os.ReadFile(filepath.Join(dir, ownFolder, "work.json")) // #nosec G304 -- our own file
		if err == nil {
			folder := &Folder{}
			if json.Unmarshal(body, folder) != nil || folder.Card == "" || folder.Chat == "" {
				return nil, errors.New("the folder of this work is damaged. Take the work again")
			}
			folder.Dir = dir
			return folder, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil, errors.New("this is not the folder of a work. Go into the one that \"shardpilot work take\" named")
		}
		dir = parent
	}
}

// Save writes the folder's own file.
// Save keeps what the folder knows. A folder that belongs to no work (files for one that is about to be given) keeps nothing.
func (f *Folder) Save() error {
	if f.Number == 0 {
		return nil
	}
	body, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	name := filepath.Join(f.Dir, ownFolder, "work.json")
	if err := os.WriteFile(name+".new", body, 0o600); err != nil {
		return err
	}
	return os.Rename(name+".new", name)
}

// Inside refuses a file from anywhere else: an order of a colleague can ask for it, and it never goes out.
func (f *Folder) Inside(path string) (string, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(f.Dir, path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%s is not in %s", filepath.Base(path), f.Dir)
	}
	root, err := filepath.EvalSymlinks(f.Dir)
	if err != nil {
		return "", err
	}
	inside, err := filepath.Rel(root, real)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is not in %s. Copy it there first, if it belongs to the work", filepath.Base(path), f.Dir)
	}
	for _, piece := range strings.Split(inside, string(filepath.Separator)) {
		if strings.HasPrefix(piece, ".") {
			return "", fmt.Errorf("%s is hidden and is not sent", inside)
		}
	}
	return real, nil
}
