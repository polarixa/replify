package exutil

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"time"
)

// GzipResult is a response read without letting net/http negotiate or decode compression, so an example
// sees exactly what the server sent.
type GzipResult struct {
	Status     int
	Header     http.Header
	Raw        []byte // the bytes on the wire
	Body       []byte // Raw, decoded when Content-Encoding is gzip
	Compressed bool   // Content-Encoding: gzip
}

// rawClient never adds Accept-Encoding and never decodes the body.
var rawClient = &http.Client{
	Timeout:   5 * time.Second,
	Transport: &http.Transport{DisableCompression: true},
}

// Fetch sends one request with exactly the given headers (use h.Add to send several Accept-Encoding lines)
// and returns the raw and the decoded body. A nil h sends no extra headers.
func Fetch(method, url string, h http.Header) (*GzipResult, error) {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return nil, err
	}
	for k, vs := range h {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	res, err := rawClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	out := &GzipResult{Status: res.StatusCode, Header: res.Header, Raw: raw, Body: raw}
	if res.Header.Get("Content-Encoding") == "gzip" {
		out.Compressed = true
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("body is not valid gzip: %w", err)
		}
		if out.Body, err = io.ReadAll(zr); err != nil {
			return nil, fmt.Errorf("decode gzip body: %w", err)
		}
	}
	return out, nil
}

// AE builds request headers with a single Accept-Encoding value ("" sends none).
func AE(v string) http.Header {
	h := http.Header{}
	if v != "" {
		h.Set("Accept-Encoding", v)
	}
	return h
}
