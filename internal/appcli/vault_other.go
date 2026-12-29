//go:build !windows

package appcli

import "errors"

const nativeStore = ""

func seal([]byte) ([]byte, error) {
	return nil, errors.New("system store requires Windows DPAPI; select --store file or --token-env explicitly")
}
func unseal(b []byte) ([]byte, error) { return seal(b) }
