package replify

import (
	"net/http"
	"strings"
)

const headerVary = "Vary"

// addVary adds token to the Vary header unless it is already covered. The check is case-insensitive and
// reads every Vary line and every comma-separated list. "Vary: *" already covers everything, so it is left alone.
func addVary(h http.Header, token string) {
	for _, line := range h[headerVary] {
		for len(line) > 0 {
			var item string
			if i := strings.IndexByte(line, ','); i >= 0 {
				item, line = line[:i], line[i+1:]
			} else {
				item, line = line, ""
			}
			item = trimOWS(item)
			if item == "*" || strings.EqualFold(item, token) {
				return
			}
		}
	}
	h.Add(headerVary, token)
}

// dropEntityHeaders removes or adjusts the entity headers that describe the uncompressed representation and
// would be wrong for the gzip one: Content-Length, Accept-Ranges and digests are removed, and a strong ETag is
// weakened ("W/" prefix) so conditional requests keep working without claiming byte equality.
func dropEntityHeaders(h http.Header) {
	h.Del(HeaderContentLength.String())
	h.Del(HeaderAcceptRanges.String())
	h.Del("Content-MD5")
	h.Del("Digest")
	h.Del("Repr-Digest")
	h.Del("Content-Digest")
	if et := h.Get(HeaderETag.String()); et != "" && !strings.HasPrefix(et, "W/") {
		h.Set(HeaderETag.String(), "W/"+et)
	}
}

// gzipSkipType reports whether a Content-Type is already compressed (or must not be compressed), so gzip
// would waste CPU or enlarge the body: images (except SVG), audio, video, archives, PDF, WOFF fonts and
// event streams (proxies and clients handle compressed SSE badly).
func gzipSkipType(ct string) bool {
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	ct = strings.ToLower(trimOWS(ct))
	switch {
	case strings.HasPrefix(ct, "image/"):
		return ct != "image/svg+xml"
	case strings.HasPrefix(ct, "video/"), strings.HasPrefix(ct, "audio/"):
		return true
	}
	switch ct {
	case "text/event-stream", "application/zip", "application/gzip", "application/x-gzip",
		"application/x-bzip2", "application/x-xz", "application/zstd", "application/x-7z-compressed",
		"application/vnd.rar", "application/x-rar-compressed", "application/pdf",
		"font/woff", "font/woff2", "application/font-woff", "application/font-woff2":
		return true
	}
	return false
}
