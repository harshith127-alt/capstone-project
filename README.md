# Capstone Project (Milestone 1) — Multi-Interface Download Accelerator

This repository is the **milestone-1 snapshot (~30%)** of my capstone project: a
Windows download accelerator written in Go that can use more than one network
adapter for the same download.

The goal of the full project is to split a file into byte ranges and download
them in parallel over different uplinks (for example Ethernet + Wi-Fi + USB
tethering), then combine them into one file.

## Current status (what works now)

This milestone delivers the **foundation** that the rest of the project builds
on:

- **Adapter discovery** — lists usable, up, non-loopback network adapters and
  their IPv4/IPv6 addresses (`mlx ifaces`).
- **Per-adapter binding (Windows)** — forces an HTTP connection out of a chosen
  adapter by setting the source address and pinning the socket with
  `IP_UNICAST_IF` / `IPV6_UNICAST_IF`.
- **Egress verification** — probes the public IP seen through each adapter, so
  you can confirm traffic is actually leaving through different links
  (`mlx probe`).
- **Range capability probe** — checks whether a URL supports HTTP byte ranges
  and reports file size/metadata (`mlx range`), which is required before a file
  can be downloaded in parallel chunks.

## Planned next (remaining work)

- Parallel range-download engine (chunk queue, multiple connections per adapter).
- Writing chunks into a single output file and reassembling correctly.
- Crash-safe resume (checkpoint of completed chunks).
- Progress reporting and a small local web UI.
- Evaluation/benchmarks (1 vs multiple connections, with/without multiple
  adapters).

## Build

Requires Go (1.22+ recommended) on Windows.

```powershell
go build -o mlx.exe ./cmd/mlx
```

## Usage

```text
mlx ifaces                        list usable network adapters
mlx probe [url] [--via iface]     show the public IP observed per adapter
mlx range <url> [--via iface]     report range support and size for a URL

--via <name|index|ip>   choose a specific adapter
--timeout <duration>    per-request timeout (default 15s)
```

Examples:

```powershell
.\mlx.exe ifaces
.\mlx.exe probe
.\mlx.exe probe --via Ethernet
.\mlx.exe range https://speed.hetzner.de/100MB.bin
```

## How this milestone works (brief)

1. `internal/netif` enumerates adapters and creates a dialer bound to one
   adapter (source address + Windows unicast-interface socket option).
2. `internal/probe` sends a request through each adapter to an IP-echo service
   and prints the observed public IP, proving per-adapter egress.
3. `internal/download` (range probe) issues a `Range: bytes=0-0` request and
   reads the `Content-Range` / `Accept-Ranges` headers to learn the file size and
   whether parallel range requests are possible.

## Notes

- Adapter pinning is implemented for Windows; other platforms build but use the
  default route.
- This is a milestone snapshot meant to show the working foundation; the
  parallel downloader and UI are the next milestones.
