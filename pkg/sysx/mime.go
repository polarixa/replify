package sysx

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"

	"github.com/polarixa/replify/pkg/strutil"
)

// MimeFromName returns a best-effort IANA media type derived from the
// extension of name. Multi-segment extensions like ".tar.gz" map to
// MimeGZIP; unknown extensions and names without an extension fall back
// to MimeOctetStream.
//
// Parameters:
//   - `name`: the filename whose extension drives the lookup.
//
// Returns:
//
// The matching IANA media type.
//
// Example:
//
//	sysx.MimeFromName("report.csv")  // "text/csv; charset=utf-8"
//	sysx.MimeFromName("dump.tar.gz") // "application/gzip"
//	sysx.MimeFromName("blob")        // "application/octet-stream"
func MimeFromName(name string) string {
	idx := strings.LastIndexByte(name, '.')
	if idx < 0 || idx == len(name)-1 {
		return MimeOctetStream
	}
	// Use the standard library's mime.TypeByExtension to get the MIME type for the extension.
	var ct = mime.TypeByExtension(name[idx:]) // This returns the MIME type with parameters, e.g., "text/html; charset=utf-8".
	if strutil.IsNotEmpty(ct) {
		return ct
	}

	switch strings.ToLower(name[idx+1:]) {
	case "txt", "log":
		return MimeText
	case "csv":
		return MimeCSV
	case "json":
		return MimeJSON
	case "xml":
		return MimeXML
	case "html", "htm":
		return MimeHTML
	case "pdf":
		return MimePDF
	case "zip":
		return MimeZIP
	case "gz", "gzip", "tgz":
		return MimeGZIP
	case "sql":
		return MimeSQL
	default:
		return MimeOctetStream
	}
}

// MimeFromContent returns the media type of the file at path, detected from
// its first 512 bytes with http.DetectContentType. The extension is ignored.
// An empty file is reported as "text/plain; charset=utf-8" and unrecognized
// binary content as [MimeOctetStream].
//
// Parameters:
//   - `path`: the file to inspect.
//
// Returns:
//
// The media type, or an empty string and an error if the file cannot be read.
//
// Example:
//
//	ct, err := sysx.MimeFromContent("upload.bin") // "image/png"
func MimeFromContent(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	buf := make([]byte, 512) // All that http.DetectContentType considers.
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	return http.DetectContentType(buf[:n]), nil
}
