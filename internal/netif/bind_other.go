//go:build !windows

package netif

import "errors"

func setUnicastIF(fd uintptr, v6 bool, ifindex int) error {
	return errors.New("egress interface binding is only implemented on Windows")
}
