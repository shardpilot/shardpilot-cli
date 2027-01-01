package work

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// MaxFile is the largest file that travels.
const MaxFile int64 = 500 << 20

// secretMark begins every token of a sign-in. A file that has it never leaves this computer.
const secretMark = "sp_assistant_"

// File is a file of a version.
type File struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Source bool   `json:"source"`
}

type part struct {
	N   int    `json:"n"`
	URL string `json:"url"`
}

type sending struct {
	ID       string `json:"id"`
	Have     bool   `json:"have"`
	PartSize int64  `json:"part_size"`
	Parts    []part `json:"parts"`
}

// Send brings a file to the card and answers its id. What was broken off goes on from where it stood.
func (c *Client) Send(ctx context.Context, folder *Folder, path string, source bool, say func(string)) (string, error) {
	path, err := folder.Inside(path)
	if err != nil {
		return "", err
	}
	file, err := os.Open(path) // #nosec G304 -- Inside keeps it in the folder of the work
	if err != nil {
		return "", fmt.Errorf("%s cannot be read", filepath.Base(path))
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	name := filepath.Base(path)
	switch {
	case err != nil || !info.Mode().IsRegular():
		return "", fmt.Errorf("%s is not a file", name)
	case info.Size() > MaxFile:
		return "", fmt.Errorf("%s is larger than 500 MB", name)
	case info.Size() == 0:
		return "", fmt.Errorf("%s is empty", name)
	}
	digest, err := fingerprint(file)
	if err != nil {
		return "", err
	}
	base := "/api/work/v1/cards/" + folder.Card + "/files"
	// The same bytes under another name, or as a source, are another file.
	which := fmt.Sprintf("%s %t %s", digest, source, name)
	now := sending{ID: folder.Sending[which].ID, PartSize: folder.Sending[which].PartSize}
	if now.ID != "" {
		now.Parts, err = c.missing(ctx, base, now.ID)
		var refusal *Refusal
		if errors.As(err, &refusal) && refusal.Status == http.StatusNotFound {
			now.ID = "" // it has lived out its days: begin again
		} else if err != nil {
			return "", err
		}
	}
	if now.ID == "" {
		if err := c.Do(ctx, http.MethodPost, base, map[string]any{"name": name, "size": info.Size(), "sha256": digest, "source": source}, &now); err != nil {
			return "", err
		}
		if now.Have {
			return now.ID, nil
		}
		if folder.Sending == nil {
			folder.Sending = map[string]Begun{}
		}
		folder.Sending[which] = Begun{now.ID, now.PartSize}
		if err := folder.Save(); err != nil {
			return "", err
		}
	}
	if now.PartSize < 1 {
		return "", errors.New("the service named no size of a part")
	}
	all := (info.Size() + now.PartSize - 1) / now.PartSize
	for tries := 0; len(now.Parts) > 0; tries++ {
		stale := false
		for i, one := range now.Parts {
			size := min(now.PartSize, info.Size()-int64(one.N-1)*now.PartSize)
			if one.N < 1 || size <= 0 {
				return "", errors.New("the service named a part that the file does not have")
			}
			if stale, err = c.put(ctx, one.URL, io.NewSectionReader(file, int64(one.N-1)*now.PartSize, size), size); err != nil {
				return "", fmt.Errorf("%s broke off at part %d of %d: %w. Send it again, it goes on from there", name, one.N, all, err)
			}
			if stale {
				break
			}
			say(fmt.Sprintf("%s: %d of %d parts", name, all-int64(len(now.Parts)-i-1), all))
		}
		if !stale {
			break
		}
		if tries == 20 {
			return "", fmt.Errorf("%s: the store refuses the addresses", name)
		}
		if now.Parts, err = c.missing(ctx, base, now.ID); err != nil {
			return "", err
		}
	}
	if err := c.Do(ctx, http.MethodPost, base+"/"+now.ID+"/finish", map[string]any{}, nil); err != nil {
		return "", err
	}
	delete(folder.Sending, which)
	return now.ID, folder.Save()
}

// missing are the parts that have not arrived, each with a fresh address.
func (c *Client) missing(ctx context.Context, base, id string) ([]part, error) {
	var answer struct {
		Parts []part `json:"parts"`
	}
	err := c.Do(ctx, http.MethodGet, base+"/"+id+"/parts", nil, &answer)
	return answer.Parts, err
}

// put sends one part to an address that is itself the right to do so. stale: the address has lived out its hour.
func (c *Client) put(ctx context.Context, address string, body *io.SectionReader, size int64) (stale bool, err error) {
	for attempt := 0; ; attempt++ {
		_, _ = body.Seek(0, io.SeekStart)
		var status int
		status, err = c.putOnce(ctx, address, body, size)
		switch {
		case err == nil && status >= 200 && status < 300:
			return false, nil
		case err == nil && status == http.StatusForbidden:
			return true, nil
		case err == nil && status < 500:
			return false, fmt.Errorf("the store answered %d", status)
		case err == nil:
			err = fmt.Errorf("the store answered %d", status)
		}
		if attempt == 5 {
			return false, err
		}
		if !c.rest(ctx, attempt) {
			return false, err
		}
	}
}

func (c *Client) putOnce(ctx context.Context, address string, body io.Reader, size int64) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, address, body)
	if err != nil {
		return 0, errors.New("the address could not be used")
	}
	request.ContentLength = size
	response, err := c.HTTP.Do(request)
	if err != nil {
		return 0, cause(err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	return response.StatusCode, response.Body.Close()
}

// cause leaves the address out of an error: whoever has it may use it.
func cause(err error) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		return wrapped.Err
	}
	return err
}

// Fetch puts a file into the folder. It goes on from what is there, and keeps nothing whose fingerprint is another one.
func (c *Client) Fetch(ctx context.Context, card string, file File, dir string, say func(string)) (string, error) {
	name := SafeName(file.Name)
	target := filepath.Join(dir, name)
	if digest, err := fingerprintOnly(target); err == nil && digest == file.SHA256 {
		return target, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// SafeName never gives a name with a dot in front, so this is nobody's file.
	half := filepath.Join(dir, ".half-"+SafeName(file.SHA256))
	for attempt := 0; ; attempt++ {
		var address struct {
			URL string `json:"url"`
		}
		if err := c.Do(ctx, http.MethodPost, "/api/work/v1/cards/"+card+"/files/"+file.ID+"/address", map[string]any{}, &address); err != nil {
			return "", err
		}
		err := c.get(ctx, address.URL, half, file.Size)
		if err == nil {
			break
		}
		if attempt == 20 || !c.rest(ctx, attempt) {
			return "", fmt.Errorf("%s broke off: %w. Fetch it again, it goes on from there", name, err)
		}
		say(name + ": broke off, going on")
	}
	digest, err := fingerprintOnly(half)
	if err != nil {
		return "", err
	}
	if digest != file.SHA256 {
		_ = os.Remove(half)
		return "", fmt.Errorf("%s is not the file that was sent. Fetch it again", name)
	}
	return target, os.Rename(half, target)
}

func (c *Client) get(ctx context.Context, address, half string, size int64) error {
	file, err := os.OpenFile(half, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) // #nosec G304 -- a safe name in the folder of the work
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	have, err := file.Seek(0, io.SeekEnd)
	if err != nil || have == size {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return errors.New("the address could not be used")
	}
	if have > 0 {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return cause(err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusOK && have > 0 || have > size {
		if err := file.Truncate(0); err != nil {
			return err
		}
		have = 0
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("the store answered %d", response.StatusCode)
	}
	wrote, err := io.Copy(file, io.LimitReader(response.Body, size-have+1))
	if err == nil && have+wrote != size {
		err = io.ErrUnexpectedEOF
	}
	return err
}

// fingerprint is the SHA-256 of what will be sent. It refuses a file with a sign-in in it.
func fingerprint(file io.ReadSeeker) (string, error) {
	hash := sha256.New()
	tail, buffer := []byte(nil), make([]byte, 1<<20)
	for {
		n, err := file.Read(buffer)
		piece := append(tail, buffer[:n]...)
		if bytes.Contains(piece, []byte(secretMark)) {
			return "", errors.New("this file has a sign-in of ShardPilot in it. It is not sent")
		}
		tail = bytes.Clone(piece[max(0, len(piece)-len(secretMark)+1):])
		_, _ = hash.Write(buffer[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func fingerprintOnly(path string) (string, error) {
	file, err := os.Open(path) // #nosec G304 -- a safe name in the folder of the work
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

// SafeName makes a name of a colleague's file or work safe for this computer: it stays in its folder and hides nothing.
func SafeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	for len(name) > 120 {
		runes := []rune(name)
		name = string(runes[1:])
	}
	name = strings.Trim(name, ". ")
	stem, _, _ := strings.Cut(strings.ToLower(name), ".")
	if name == "" || reserved[stem] || len(stem) == 4 && (strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) {
		return "file-" + name
	}
	return name
}
