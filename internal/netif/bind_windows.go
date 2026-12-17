//go:build windows

package netif

import (
	"errors"
	"syscall"
)

// Winsock option numbers (ws2ipdef.h): IP_UNICAST_IF and IPV6_UNICAST_IF.
const (
	ipUnicastIF   = 31
	ipv6UnicastIF = 31
)

func setUnicastIF(fd uintptr, v6 bool, ifindex int) error {
	if ifindex <= 0 || ifindex > 0xFFFFFF {
		return errors.New("invalid interface index")
	}
	level := syscall.IPPROTO_IP
	opt := ipUnicastIF
	if v6 {
		level = syscall.IPPROTO_IPV6
		opt = ipv6UnicastIF
	}
	// Winsock IP_UNICAST_IF expects network byte order; IPV6_UNICAST_IF expects host byte order.
	value := ifindex
	if !v6 {
		value = int(reverseBytes32(uint32(ifindex)))
	}
	return syscall.SetsockoptInt(syscall.Handle(fd), level, opt, value)
}

func reverseBytes32(v uint32) uint32 {
	return v<<24 | (v&0xFF00)<<8 | (v>>8)&0xFF00 | v>>24
}
