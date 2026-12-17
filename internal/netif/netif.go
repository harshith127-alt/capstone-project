package netif

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Interface is one usable network adapter with a preferred source address.
type Interface struct {
	Index int
	Name  string
	IPv4  net.IP
	IPv6  net.IP
}

func (i Interface) String() string {
	addr := "no-ip"
	if i.IPv4 != nil {
		addr = i.IPv4.String()
	} else if i.IPv6 != nil {
		addr = i.IPv6.String()
	}
	return fmt.Sprintf("%s (idx %d, %s)", i.Name, i.Index, addr)
}

// List returns all up, non-loopback adapters that have an IPv4 or IPv6 address.
func List() ([]Interface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []Interface
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		entry := Interface{Index: iface.Index, Name: iface.Name}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP
			if ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				if entry.IPv4 == nil {
					entry.IPv4 = v4
				}
			} else if entry.IPv6 == nil {
				entry.IPv6 = ip
			}
		}
		if entry.IPv4 == nil && entry.IPv6 == nil {
			continue
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Index != out[b].Index {
			return out[a].Index < out[b].Index
		}
		return out[a].Name < out[b].Name
	})
	return out, nil
}

// Select resolves sel against an exact name, numeric index, IP, or name substring.
func Select(sel string) (Interface, error) {
	list, err := List()
	if err != nil {
		return Interface{}, err
	}
	sel = strings.TrimSpace(sel)
	if sel == "" {
		return Interface{}, fmt.Errorf("empty interface selector")
	}
	if idx, err := strconv.Atoi(sel); err == nil {
		for _, i := range list {
			if i.Index == idx {
				return i, nil
			}
		}
	}
	lower := strings.ToLower(sel)
	for _, i := range list {
		if strings.ToLower(i.Name) == lower {
			return i, nil
		}
	}
	for _, i := range list {
		if (i.IPv4 != nil && i.IPv4.String() == sel) || (i.IPv6 != nil && i.IPv6.String() == sel) {
			return i, nil
		}
	}
	for _, i := range list {
		if strings.Contains(strings.ToLower(i.Name), lower) {
			return i, nil
		}
	}
	var names []string
	for _, i := range list {
		names = append(names, fmt.Sprintf("%q (idx %d)", i.Name, i.Index))
	}
	return Interface{}, fmt.Errorf("interface %q not found; available: %s", sel, strings.Join(names, ", "))
}

// NewDialer returns a dial function that forces TCP egress through iface.
func NewDialer(iface Interface, timeout time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		families := []string{"tcp4", "tcp6"}
		switch {
		case iface.IPv4 == nil && iface.IPv6 == nil:
			return nil, fmt.Errorf("interface %s has no usable address", iface.Name)
		case iface.IPv4 == nil:
			families = []string{"tcp6"}
		case iface.IPv6 == nil:
			families = []string{"tcp4"}
		}
		var lastErr error
		for _, fam := range families {
			var src net.IP
			if fam == "tcp4" {
				src = iface.IPv4
			} else {
				src = iface.IPv6
			}
			d := &net.Dialer{
				Timeout:   timeout,
				LocalAddr: &net.TCPAddr{IP: src},
			}
			d.Control = func(_, _ string, c syscall.RawConn) error {
				var serr error
				cerr := c.Control(func(fd uintptr) {
					serr = setUnicastIF(fd, fam == "tcp6", iface.Index)
				})
				if cerr != nil {
					return cerr
				}
				return serr
			}
			conn, err := d.DialContext(ctx, fam, addr)
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		return nil, lastErr
	}
}
