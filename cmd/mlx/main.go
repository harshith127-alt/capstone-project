package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"text/tabwriter"
	"time"

	"mlx/internal/download"
	"mlx/internal/netif"
	"mlx/internal/probe"
)

const defaultProbeURL = "https://api.ipify.org"

func usage() {
	fmt.Fprint(os.Stderr, `mlx - multi-interface download accelerator (milestone 1)

This milestone demonstrates the foundation of the project:
- list usable network adapters
- bind an HTTP request to a specific adapter
- probe the public IP observed through each adapter
- detect whether a URL supports byte-range requests and report its size

Usage:
  mlx ifaces                        list usable network adapters
  mlx probe [url] [--via iface]     show the public IP observed per adapter
  mlx range <url> [--via iface]     report range support and size for a URL

Flags:
  --via <name|index|ip>   use only this adapter (default: all for probe, first for range)
  --timeout <duration>    per-request timeout (default 15s)
`)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "ifaces":
		if err := printIfaces(); err != nil {
			fail(err)
		}
	case "probe":
		cmdProbe(os.Args[2:])
	case "range":
		cmdRange(os.Args[2:])
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}

func printIfaces() error {
	list, err := netif.List()
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Println("no usable interfaces")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "IDX\tNAME\tIPv4\tIPv6")
	for _, i := range list {
		v4, v6 := "-", "-"
		if i.IPv4 != nil {
			v4 = i.IPv4.String()
		}
		if i.IPv6 != nil {
			v6 = i.IPv6.String()
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", i.Index, i.Name, v4, v6)
	}
	return w.Flush()
}

func cmdProbe(args []string) {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	via := fs.String("via", "", "adapter name, index, or source IP")
	timeout := fs.Duration("timeout", 15*time.Second, "per-request timeout")
	fs.Usage = func() {
		usage()
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	url := defaultProbeURL
	if fs.NArg() > 0 {
		url = fs.Arg(0)
	}

	var targets []netif.Interface
	if *via != "" {
		iface, err := netif.Select(*via)
		if err != nil {
			fail(err)
		}
		targets = []netif.Interface{iface}
	} else {
		list, err := netif.List()
		if err != nil {
			fail(err)
		}
		targets = list
	}
	if len(targets) == 0 {
		fail(fmt.Errorf("no usable interfaces to probe"))
	}

	results := probe.All(context.Background(), targets, url, *timeout)
	failed := false
	okCount := 0
	ips := map[string]int{}
	for _, r := range results {
		if r.Err != nil {
			failed = true
			fmt.Printf("%-32s FAIL  %v\n", r.Interface.String(), r.Err)
			continue
		}
		okCount++
		ips[r.IP]++
		fmt.Printf("%-32s -> %s  (%d ms, %s)\n", r.Interface.String(), r.IP, r.Latency.Milliseconds(), r.Remote)
	}

	if okCount > 1 && len(ips) == 1 {
		var ip string
		for k := range ips {
			ip = k
		}
		fmt.Fprintf(os.Stderr, "\nWARNING: all %d adapters report the same public IP (%s);\n", okCount, ip)
		fmt.Fprintln(os.Stderr, "egress binding is not splitting traffic. Turn off VPNs (e.g. Cloudflare WARP)")
		fmt.Fprintln(os.Stderr, "and make sure both links (Wi-Fi + tethering) are actually connected.")
		os.Exit(1)
	}
	if failed {
		os.Exit(1)
	}
}

func cmdRange(args []string) {
	fs := flag.NewFlagSet("range", flag.ExitOnError)
	via := fs.String("via", "", "adapter name, index, or source IP")
	timeout := fs.Duration("timeout", 15*time.Second, "per-request timeout")
	fs.Usage = func() {
		usage()
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "error: range requires a URL")
		fs.Usage()
		os.Exit(2)
	}
	rawURL := fs.Arg(0)

	var iface netif.Interface
	var err error
	if *via != "" {
		iface, err = netif.Select(*via)
	} else {
		list, lerr := netif.List()
		if lerr != nil {
			fail(lerr)
		}
		if len(list) == 0 {
			fail(fmt.Errorf("no usable interfaces"))
		}
		iface = list[0]
	}
	if err != nil {
		fail(err)
	}

	client := newBoundClient(iface, *timeout)
	info, err := download.ProbeRange(context.Background(), client, rawURL)
	if err != nil {
		fail(err)
	}

	fmt.Printf("url:            %s\n", info.URL)
	fmt.Printf("via:            %s\n", iface.String())
	if info.Size > 0 {
		fmt.Printf("size:           %d bytes\n", info.Size)
	} else {
		fmt.Printf("size:           unknown\n")
	}
	fmt.Printf("accept-ranges:  %v\n", info.AcceptRanges)
	if info.ETag != "" {
		fmt.Printf("etag:           %s\n", info.ETag)
	}
	if info.LastModified != "" {
		fmt.Printf("last-modified:  %s\n", info.LastModified)
	}
	if info.ContentType != "" {
		fmt.Printf("content-type:   %s\n", info.ContentType)
	}
	if info.Filename != "" {
		fmt.Printf("filename:       %s\n", info.Filename)
	}
	if !info.AcceptRanges {
		fmt.Fprintln(os.Stderr, "\nwarning: server does not advertise range support; multi-connection download may not work")
	}
}

func newBoundClient(iface netif.Interface, timeout time.Duration) *http.Client {
	tr := &http.Transport{
		DialContext:           netif.NewDialer(iface, timeout),
		DisableKeepAlives:     true,
		ForceAttemptHTTP2:     false,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	return &http.Client{Transport: tr, Timeout: timeout}
}
