package work

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

var (
	crypt32   = syscall.NewLazyDLL("crypt32.dll")
	protect   = crypt32.NewProc("CryptProtectData")
	unprotect = crypt32.NewProc("CryptUnprotectData")
	localFree = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type blob struct {
	size uint32
	data *byte
}

// seal uses the protection of Windows for data of the signed-in user: a copy of the file is worth nothing elsewhere.
func seal(call *syscall.LazyProc, in []byte) ([]byte, error) {
	if len(in) == 0 {
		return nil, errors.New("nothing kept")
	}
	from, to := blob{uint32(len(in)), &in[0]}, blob{}
	const noWindow = 1
	ok, _, err := call.Call(uintptr(unsafe.Pointer(&from)), 0, 0, 0, 0, noWindow, uintptr(unsafe.Pointer(&to)))
	if ok == 0 {
		return nil, err
	}
	defer func() { _, _, _ = localFree.Call(uintptr(unsafe.Pointer(to.data))) }()
	return append([]byte(nil), unsafe.Slice(to.data, to.size)...), nil
}

func keeper(dir string) (func() ([]byte, error), func([]byte) error) {
	name := filepath.Join(dir, "signed-in")
	read := func() ([]byte, error) {
		sealed, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		return seal(unprotect, sealed)
	}
	keep := func(body []byte) error {
		sealed, err := seal(protect, body)
		if err != nil {
			return err
		}
		return writeWhole(name, sealed)
	}
	return read, keep
}
