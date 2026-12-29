package appcli

import (
	"bytes"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const nativeStore = "system"

func seal(data []byte) ([]byte, error)   { return protect(data, false) }
func unseal(data []byte) ([]byte, error) { return protect(data, true) }

// Use current-user DPAPI; never request machine-wide decryption or a desktop prompt.
func protect(data []byte, decode bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty credential")
	}
	in := windows.DataBlob{Data: &data[0], Size: uint32(len(data))}
	var out windows.DataBlob
	var err error
	if decode {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return bytes.Clone(unsafe.Slice(out.Data, out.Size)), nil
}
