package uploadapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"
)

// Client calls the upload API. A status of 400 or more is returned in Reply,
// not as an error.
type Client struct {
	Base, Token string
	HTTP        *http.Client
}

// Reply is the part of a response that the examples use.
type Reply struct {
	Status  int             `json:"-"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
	Reason  struct {
		Code string `json:"code"`
	} `json:"reason"`
}

// Digest is the SHA-256 of data in hex.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Chunk returns chunk number index of data.
func Chunk(data []byte, size, index int) []byte {
	return data[index*size : min((index+1)*size, len(data))]
}

// Do sends one request.
func (c Client) Do(ctx context.Context, method, path string, body []byte, h http.Header) (reply Reply, err error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, bytes.NewReader(body))
	if err != nil {
		return reply, err
	}
	maps.Copy(req.Header, h)
	req.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return reply, err
	}
	defer func() {
		if cerr := res.Body.Close(); err == nil {
			err = cerr
		}
	}()
	raw, err := io.ReadAll(res.Body)
	if err == nil && len(raw) > 0 && strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		err = json.Unmarshal(raw, &reply)
	}
	reply.Status = res.StatusCode
	return reply, err
}

// Create starts an upload of data.
func (c Client) Create(ctx context.Context, filename string, data []byte) (Upload, error) {
	body, err := json.Marshal(Spec{Filename: filename, Size: int64(len(data)), SHA256: Digest(data)})
	if err != nil {
		return Upload{}, err
	}
	return decode[Upload](c.Do(ctx, http.MethodPost, "/v1/uploads", body, nil))
}

// PutChunk sends one chunk with its checksum.
func (c Client) PutChunk(ctx context.Context, id string, index int, chunk []byte) (Reply, error) {
	h := http.Header{}
	h.Set(ChecksumHeader, Digest(chunk))
	return c.Do(ctx, http.MethodPut, "/v1/uploads/"+id+"/chunks/"+strconv.Itoa(index), chunk, h)
}

// Status asks which chunks are missing.
func (c Client) Status(ctx context.Context, id string) (Upload, error) {
	return decode[Upload](c.Do(ctx, http.MethodGet, "/v1/uploads/"+id, nil, nil))
}

// Complete asks the server to assemble the file.
func (c Client) Complete(ctx context.Context, id string) (Reply, error) {
	return c.Do(ctx, http.MethodPost, "/v1/uploads/"+id+"/complete", nil, nil)
}

// Abort cancels an upload.
func (c Client) Abort(ctx context.Context, id string) (Reply, error) {
	return c.Do(ctx, http.MethodDelete, "/v1/uploads/"+id, nil, nil)
}

// decode reads the data of a successful reply into T.
func decode[T any](reply Reply, err error) (v T, _ error) {
	if err != nil {
		return v, err
	}
	if reply.Status >= http.StatusBadRequest {
		return v, &Error{reply.Status, reply.Message}
	}
	return v, json.Unmarshal(reply.Data, &v)
}
