package download

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Info describes a remote resource's range support and identity.
type Info struct {
	URL          string
	Size         int64
	AcceptRanges bool
	ETag         string
	LastModified string
	ContentType  string
	Filename     string
}

// ProbeRange determines whether url supports byte ranges and, when possible,
// the total resource size. It issues a one-byte ranged GET and falls back to
// the whole-object headers when the server ignores the range.
func ProbeRange(ctx context.Context, client *http.Client, rawURL string) (Info, error) {
	info := Info{URL: rawURL}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return info, err
	}
	req.Header.Set("Range", "bytes=0-0")
	req.Header.Set("Accept-Encoding", "identity")

	resp, err := client.Do(req)
	if err != nil {
		return info, err
	}
	defer resp.Body.Close()

	info.ETag = resp.Header.Get("ETag")
	info.LastModified = resp.Header.Get("Last-Modified")
	info.ContentType = resp.Header.Get("Content-Type")
	info.Filename = filenameFor(resp, rawURL)

	switch resp.StatusCode {
	case http.StatusPartialContent:
		info.AcceptRanges = true
		total, err := parseContentRangeTotal(resp.Header.Get("Content-Range"))
		if err != nil {
			return info, err
		}
		info.Size = total
		// Drain the single byte so the connection can be reused.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1))
	case http.StatusOK:
		info.AcceptRanges = strings.Contains(strings.ToLower(resp.Header.Get("Accept-Ranges")), "bytes")
		if resp.ContentLength >= 0 {
			info.Size = resp.ContentLength
		}
		// The server sent the whole body; do not read it here.
		return info, nil
	default:
		return info, fmt.Errorf("unexpected status %s from %s", resp.Status, rawURL)
	}
	return info, nil
}

// parseContentRangeTotal extracts the total size from a Content-Range value
// such as "bytes 0-0/12345". A "*" total yields an error.
func parseContentRangeTotal(v string) (int64, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, fmt.Errorf("missing Content-Range")
	}
	slash := strings.LastIndexByte(v, '/')
	if slash < 0 || slash == len(v)-1 {
		return 0, fmt.Errorf("malformed Content-Range %q", v)
	}
	total := v[slash+1:]
	if total == "*" {
		return 0, fmt.Errorf("unknown total size in Content-Range %q", v)
	}
	n, err := strconv.ParseInt(total, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("malformed Content-Range total %q", total)
	}
	return n, nil
}

// filenameFor prefers Content-Disposition, then the URL path base.
func filenameFor(resp *http.Response, rawURL string) string {
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if name := filenameFromDisposition(cd); name != "" {
			return name
		}
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	base := path.Base(u.Path)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

// filenameFromDisposition extracts filename= / filename*= from a header value.
func filenameFromDisposition(cd string) string {
	for _, part := range strings.Split(cd, ";") {
		part = strings.TrimSpace(part)
		lower := strings.ToLower(part)
		if strings.HasPrefix(lower, "filename*=") {
			val := part[len("filename*="):]
			// RFC 5987: charset'lang'percent-encoded
			if i := strings.IndexByte(val, '\''); i >= 0 {
				if j := strings.IndexByte(val[i+1:], '\''); j >= 0 {
					val = val[i+1+j+1:]
				}
			}
			if dec, err := url.QueryUnescape(val); err == nil {
				return dec
			}
			return val
		}
		if strings.HasPrefix(lower, "filename=") {
			val := strings.Trim(part[len("filename="):], `"`)
			if val != "" {
				return val
			}
		}
	}
	return ""
}
