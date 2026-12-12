package replify

import (
	"net/http"
	"strings"
)

// acceptsGzip reports whether the request headers allow a gzip-encoded response, following RFC 9110
// section 12.5.3.
//
// Rules:
//   - All Accept-Encoding header lines are read as one comma-separated list.
//   - Coding names are case-insensitive, and "x-gzip" is an alias of "gzip".
//   - A q value has at most three decimals and lies in [0, 1]; "q=0" and "q=0.0" mean "not acceptable".
//     An entry with a malformed q is treated as not acceptable (the conservative choice).
//   - An explicit gzip entry decides, even when it is "gzip;q=0" and a wildcard is present. Without one,
//     "*" with a positive q accepts gzip.
//   - A missing or empty header, and "identity" alone, do not accept gzip.
//
// It does not allocate and never panics, whatever the input.
func acceptsGzip(h http.Header) bool {
	const unset = -1
	gzipQ, starQ := unset, unset
	for _, line := range h[HeaderAcceptEncoding.String()] {
		for len(line) > 0 {
			var item string
			if i := strings.IndexByte(line, ','); i >= 0 {
				item, line = line[:i], line[i+1:]
			} else {
				item, line = line, ""
			}
			name, q := parseCoding(item)
			switch {
			case name == "*":
				if q > starQ {
					starQ = q
				}
			case strings.EqualFold(name, "gzip"), strings.EqualFold(name, "x-gzip"):
				if q > gzipQ {
					gzipQ = q
				}
			}
		}
	}
	if gzipQ != unset {
		return gzipQ > 0
	}
	return starQ > 0
}

// parseCoding splits one list item ("gzip;q=0.5") into its coding name and its weight in thousandths.
// The weight defaults to 1000 and is 0 for a malformed q value.
func parseCoding(item string) (name string, q int) {
	item = trimOWS(item)
	q = 1000
	before, after, ok := strings.Cut(item, ";")
	if !ok {
		return item, q
	}
	name, params := trimOWS(before), after
	for len(params) > 0 {
		var p string
		if j := strings.IndexByte(params, ';'); j >= 0 {
			p, params = params[:j], params[j+1:]
		} else {
			p, params = params, ""
		}
		p = trimOWS(p)
		if len(p) >= 2 && (p[0] == 'q' || p[0] == 'Q') {
			rest := trimOWS(p[1:])
			if len(rest) > 0 && rest[0] == '=' {
				v, ok := parseQValue(trimOWS(rest[1:]))
				if !ok {
					v = 0
				}
				q = v
			}
		}
	}
	return name, q
}

// parseQValue parses an RFC 9110 qvalue ("0", "0.5", "1", "1.000") into thousandths.
// It returns false for malformed values.
func parseQValue(s string) (int, bool) {
	if s == "" || len(s) > 5 {
		return 0, false
	}
	if s[0] != '0' && s[0] != '1' {
		return 0, false
	}
	v := int(s[0]-'0') * 1000
	if len(s) == 1 {
		return v, true
	}
	if s[1] != '.' || len(s) == 2 {
		return 0, false
	}
	scale := 100
	for _, c := range []byte(s[2:]) {
		if c < '0' || c > '9' {
			return 0, false
		}
		v += int(c-'0') * scale
		scale /= 10
	}
	if v > 1000 {
		return 0, false
	}
	return v, true
}

// trimOWS trims optional whitespace (space and tab) from both ends of s.
func trimOWS(s string) string {
	return strings.Trim(s, " \t")
}
