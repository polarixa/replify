package snapshotapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

// Token is the fake bearer token of the examples.
const Token = "example-token"

// NewHandler serves the snapshot API for any Service, below
// /v1/projects/{project}:
//
//	POST /snapshots          take one             201
//	GET  /snapshots          list                 200
//	GET  /snapshots/{id}     one with manifest    200
//	GET  /diff?from=&to=     what changed         200
//	GET  /manifest           current manifest     200, 304
//	GET  /files/{name...}    one file             200
func NewHandler(svc Service, token string) http.Handler {
	mux := http.NewServeMux()
	const base = "/v1/projects/{project}"
	mux.HandleFunc("POST "+base+"/snapshots", func(rw http.ResponseWriter, r *http.Request) {
		info, err := svc.Create(r.Context(), r.PathValue("project"))
		if err != nil {
			writeError(rw, err)
			return
		}
		rw.Header().Set("Location", r.URL.Path+"/"+info.ID)
		replify.New().WithHeader(replify.Created).WithBody(info).WriteJSON(rw)
	})
	mux.HandleFunc("GET "+base+"/snapshots", func(rw http.ResponseWriter, r *http.Request) {
		list, err := svc.List(r.Context(), r.PathValue("project"))
		writeResult(rw, list, err)
	})
	mux.HandleFunc("GET "+base+"/snapshots/{id}", func(rw http.ResponseWriter, r *http.Request) {
		snapshot, err := svc.Get(r.Context(), r.PathValue("project"), r.PathValue("id"))
		writeResult(rw, snapshot, err)
	})
	mux.HandleFunc("GET "+base+"/diff", func(rw http.ResponseWriter, r *http.Request) {
		from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
		if from == "" {
			writeError(rw, &Error{http.StatusBadRequest, "from is required"})
			return
		}
		delta, err := svc.Diff(r.Context(), r.PathValue("project"), from, to)
		writeResult(rw, delta, err)
	})
	mux.HandleFunc("GET "+base+"/manifest", func(rw http.ResponseWriter, r *http.Request) {
		res, err := svc.Export(r.Context(), r.PathValue("project"))
		if err != nil {
			writeError(rw, err)
			return
		}
		defer func() {
			if err := res.Close(); err != nil {
				slogger.Warn("close manifest", slogger.Err(err))
			}
		}()
		data, err := res.ReadAll()
		if err != nil {
			writeError(rw, err)
			return
		}
		sum := sha256.Sum256([]byte(data))
		rw.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
		rw.Header().Set("Content-Type", res.ContentType())
		rw.Header().Set("Content-Disposition", `attachment; filename="`+res.Name()+`"`)
		// ServeContent answers 304 when If-None-Match holds the ETag.
		http.ServeContent(rw, r, res.Name(), time.Time{}, strings.NewReader(data))
	})
	mux.HandleFunc("GET "+base+"/files/{name...}", func(rw http.ResponseWriter, r *http.Request) {
		data, err := svc.ReadFile(r.Context(), r.PathValue("project"), r.PathValue("name"))
		if err != nil {
			writeError(rw, err)
			return
		}
		rw.Header().Set("Content-Type", "application/octet-stream")
		rw.Header().Set("X-Content-Type-Options", "nosniff")
		if _, err := rw.Write(data); err != nil {
			slogger.Warn("write file", slogger.Err(err))
		}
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

func writeResult(rw http.ResponseWriter, body any, err error) {
	if err != nil {
		writeError(rw, err)
		return
	}
	replify.New().WithHeader(replify.OK).WithBody(body).WriteJSON(rw)
}

// writeError answers with the status of err. An error from replify.FS is a
// ready response without paths; its Error() text has paths and is not sent.
func writeError(rw http.ResponseWriter, err error) {
	var own *Error
	if errors.As(err, &own) {
		status := replify.Header().WithCode(own.Status).WithText(http.StatusText(own.Status))
		replify.New().WithHeader(status).WithMessage(own.Message).WriteJSON(rw)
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
