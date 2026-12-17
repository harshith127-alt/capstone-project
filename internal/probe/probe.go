package probe

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"mlx/internal/netif"
)

// Result is the outcome of fetching a public-IP echo URL through one adapter.
type Result struct {
	Interface netif.Interface
	IP        string
	Remote    string
	Latency   time.Duration
	Err       error
}

// One fetches url through iface and parses the response body as an IP address.
func One(ctx context.Context, iface netif.Interface, url string, timeout time.Duration) Result {
	res := Result{Interface: iface}
	tr := &http.Transport{
		DialContext:           netif.NewDialer(iface, timeout),
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	client := &http.Client{Transport: tr, Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		res.Err = err
		return res
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		tr.CloseIdleConnections()
		res.Err = err
		return res
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	tr.CloseIdleConnections()
	res.Latency = time.Since(start)
	if resp.Request != nil && resp.Request.URL != nil {
		res.Remote = resp.Request.URL.Host
	}
	if readErr != nil {
		res.Err = readErr
		return res
	}
	if resp.StatusCode != http.StatusOK {
		res.Err = fmt.Errorf("HTTP %s from %s", resp.Status, url)
		return res
	}
	text := strings.TrimSpace(string(body))
	if net.ParseIP(text) == nil {
		if len(text) > 120 {
			text = text[:120] + "..."
		}
		res.Err = fmt.Errorf("unexpected body %q from %s (captive portal?)", text, url)
		return res
	}
	res.IP = text
	return res
}

// All probes every interface concurrently, preserving input order.
func All(ctx context.Context, ifaces []netif.Interface, url string, timeout time.Duration) []Result {
	results := make([]Result, len(ifaces))
	var wg sync.WaitGroup
	for i, iface := range ifaces {
		wg.Add(1)
		go func(i int, iface netif.Interface) {
			defer wg.Done()
			results[i] = One(ctx, iface, url, timeout)
		}(i, iface)
	}
	wg.Wait()
	return results
}
