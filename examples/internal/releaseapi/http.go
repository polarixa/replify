package releaseapi

import (
	"bytes"
	"crypto/subtle"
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

// maxArchive bounds an uploaded zip file.
const maxArchive = 512 << 10

// NewHandler serves the deployment API for any Service. The /v1 routes need the
// token; the site is public.
//
//	PUT    /v1/releases/{version}           upload a zip   201
//	GET    /v1/releases                     list           200
//	POST   /v1/releases/{version}/activate  switch         200  (If-Match optional)
//	POST   /v1/rollback                     switch back    200
//	DELETE /v1/releases/{version}           remove         204
//	GET    /site/{name...}                  current site   200
func NewHandler(svc Service, token string) http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("PUT /v1/releases/{version}", func(rw http.ResponseWriter, r *http.Request) {
		body := http.MaxBytesReader(rw, r.Body, maxArchive)
		release, err := svc.Publish(r.Context(), r.PathValue("version"), body)
		if err != nil {
			writeError(rw, err)
			return
		}
		replify.New().WithHeader(replify.Created).WithBody(release).WriteJSON(rw)
	})
	api.HandleFunc("GET /v1/releases", func(rw http.ResponseWriter, r *http.Request) {
		list, err := svc.List(r.Context())
		writeResult(rw, list, err)
	})
	api.HandleFunc("POST /v1/releases/{version}/activate", func(rw http.ResponseWriter, r *http.Request) {
		expect := strings.Trim(r.Header.Get("If-Match"), `"`)
		d, err := svc.Activate(r.Context(), r.PathValue("version"), expect)
		writeResult(rw, d, err)
	})
	api.HandleFunc("POST /v1/rollback", func(rw http.ResponseWriter, r *http.Request) {
		d, err := svc.Rollback(r.Context())
		writeResult(rw, d, err)
	})
	api.HandleFunc("DELETE /v1/releases/{version}", func(rw http.ResponseWriter, r *http.Request) {
		if err := svc.Delete(r.Context(), r.PathValue("version")); err != nil {
			writeError(rw, err)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	})

	mux := http.NewServeMux()
	mux.Handle("/v1/", auth(token, api))
	mux.HandleFunc("GET /site/{name...}", func(rw http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if name == "" {
			name = "index.html"
		}
		data, err := svc.File(r.Context(), "", name)
		if err != nil {
			writeError(rw, err)
			return
		}
		// The type follows from the name; a new release must be seen at once.
		rw.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(rw, r, name, time.Time{}, bytes.NewReader(data))
	})
	return mux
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
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		err = &Error{http.StatusRequestEntityTooLarge, "archive is too large"}
	}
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
