package uploadapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

// Token is the fake bearer token of the examples.
const Token = "example-token"

// ChecksumHeader carries the SHA-256 of one chunk.
const ChecksumHeader = "X-Chunk-SHA256"

// NewHandler serves the upload API for any Service:
//
//	POST   /v1/uploads                      start        201
//	PUT    /v1/uploads/{id}/chunks/{index}  send a chunk 204
//	GET    /v1/uploads/{id}                 status       200
//	POST   /v1/uploads/{id}/complete        assemble     200
//	DELETE /v1/uploads/{id}                 abort        204
//
// maxChunk bounds the body of a chunk request.
func NewHandler(svc Service, token string, maxChunk int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/uploads", func(rw http.ResponseWriter, r *http.Request) {
		var spec Spec
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 4<<10)).Decode(&spec); err != nil {
			writeError(rw, &Error{http.StatusBadRequest, "invalid JSON body"})
			return
		}
		u, err := svc.Create(r.Context(), spec)
		if err != nil {
			writeError(rw, err)
			return
		}
		rw.Header().Set("Location", "/v1/uploads/"+u.ID)
		replify.New().WithHeader(replify.Created).WithBody(u).WriteJSON(rw)
	})
	mux.HandleFunc("PUT /v1/uploads/{id}/chunks/{index}", func(rw http.ResponseWriter, r *http.Request) {
		index, err := strconv.Atoi(r.PathValue("index"))
		if err != nil {
			writeError(rw, &Error{http.StatusBadRequest, "chunk index must be a number"})
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, int64(maxChunk)))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				writeError(rw, &Error{http.StatusRequestEntityTooLarge, "chunk is too large"})
				return
			}
			writeError(rw, &Error{http.StatusBadRequest, "cannot read the chunk"})
			return
		}
		if err := svc.PutChunk(r.Context(), r.PathValue("id"), index, data, r.Header.Get(ChecksumHeader)); err != nil {
			writeError(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /v1/uploads/{id}", func(rw http.ResponseWriter, r *http.Request) {
		u, err := svc.Status(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(rw, err)
			return
		}
		replify.New().WithHeader(replify.OK).WithBody(u).WriteJSON(rw)
	})
	mux.HandleFunc("POST /v1/uploads/{id}/complete", func(rw http.ResponseWriter, r *http.Request) {
		res, err := svc.Complete(r.Context(), r.PathValue("id"))
		if err != nil {
			writeError(rw, err)
			return
		}
		replify.New().WithHeader(replify.OK).WithBody(res).WriteJSON(rw)
	})
	mux.HandleFunc("DELETE /v1/uploads/{id}", func(rw http.ResponseWriter, r *http.Request) {
		if err := svc.Abort(r.Context(), r.PathValue("id")); err != nil {
			writeError(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})
	return auth(token, mux)
}

func auth(token string, next http.Handler) http.Handler {
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			writeError(rw, &Error{http.StatusUnauthorized, "missing or wrong token"})
			return
		}
		next.ServeHTTP(rw, r)
	})
}

// writeError answers with the status of err. An error from replify.FS is a
// ready response without paths; its Error() text has paths and is not sent.
func writeError(rw http.ResponseWriter, err error) {
	var own *Error
	if errors.As(err, &own) {
		replify.New().WithHeader(replify.Header().WithCode(own.Status).WithText(http.StatusText(own.Status))).WithMessage(own.Message).WriteJSON(rw)
		return
	}
	var response interface {
		error
		StatusCode() int
		JSON() string
	}
	if errors.As(err, &response) {
		rw.Header().Set("Content-Type", "application/json; charset=utf-8")
		rw.WriteHeader(response.StatusCode())
		if _, werr := io.WriteString(rw, response.JSON()); werr != nil {
			slogger.Warn("write response", slogger.Err(werr))
		}
		return
	}
	slogger.Error("request failed", slogger.Err(err))
	replify.New().WithHeader(replify.InternalServerError).WithMessage("internal error").WriteJSON(rw)
}
