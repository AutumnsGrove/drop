package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/AutumnsGrove/parcel/internal/library"
	"github.com/AutumnsGrove/parcel/internal/share"
)

// transferIdle is how long an upload or download may sit idle before its deadline kills it. Every
// chunk of data slides the deadline forward, so a slow phone finishes a 2 GB file and a stalled
// client is still cut off after 30 s (D17).
const transferIdle = 30 * time.Second

// maxJSONBody is the most any JSON request body may be; the bodies here are one field.
const maxJSONBody = 4 << 10

// errBadRequest marks a body the server could not read as the API asks.
var errBadRequest = errors.New("bad request")

func registerFiles(mux *http.ServeMux, lib *library.Library) {
	mux.HandleFunc("GET /api/files", filesList(lib))
	mux.HandleFunc("POST /api/files", filesUpload(lib))
	mux.HandleFunc("GET /api/files/{id}/download", filesDownload(lib))
	mux.HandleFunc("PATCH /api/files/{id}", filesKeep(lib))
	mux.HandleFunc("DELETE /api/files/{id}", filesDelete(lib))
	mux.HandleFunc("GET /api/settings", settingsGet(lib))
	mux.HandleFunc("PATCH /api/settings", settingsPatch(lib))
	registerShares(mux, lib)
}

type listResponse struct {
	Files []library.File `json:"files"`
	Now   int64          `json:"now"`
}

func filesList(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		files, err := lib.List(r.Context())
		if err != nil {
			fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, listResponse{Files: files, Now: lib.Now()})
	}
}

func filesUpload(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		keep := library.Keep(r.URL.Query().Get("keep"))
		if keep != "" && !keep.Valid() {
			fail(w, r, library.ErrInvalidKeep)
			return
		}
		rc := http.NewResponseController(w)
		slide := func() { _ = rc.SetReadDeadline(time.Now().Add(transferIdle)) }
		slide()
		// The write deadline was set when the headers arrived, so after a long upload every reply,
		// failures included, needs a fresh one before it is written.
		refreshWrite := func() { _ = rc.SetWriteDeadline(time.Now().Add(transferIdle)) }
		failWrite := func(err error) {
			refreshWrite()
			fail(w, r, err)
		}
		r.Body = &slideBody{r: r.Body, slide: slide}
		parts, err := r.MultipartReader()
		if err != nil {
			failWrite(fmt.Errorf("%w: %w", errBadRequest, err))
			return
		}
		for {
			part, err := parts.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				failWrite(bodyError(err))
				return
			}
			if part.FormName() != "file" {
				_ = part.Close()
				continue
			}
			file, err := lib.Upload(r.Context(), part.FileName(), keep, part)
			if err != nil {
				failWrite(err)
				return
			}
			refreshWrite()
			writeJSON(w, http.StatusCreated, file)
			return
		}
		failWrite(fmt.Errorf("%w: no file part", errBadRequest))
	}
}

func filesDownload(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		file, f, err := lib.Open(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, r, err)
			return
		}
		defer func() { _ = f.Close() }()
		rc := http.NewResponseController(w)
		slide := func() { _ = rc.SetWriteDeadline(time.Now().Add(transferIdle)) }
		slide()
		h := w.Header()
		// Never the type the uploader claimed: a file is a download, not a page.
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", contentDisposition(file.Name))
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(&slideWriter{w: w, slide: slide}, r, "", time.Time{}, f)
	}
}

type keepBody struct {
	Keep string `json:"keep"`
}

func filesKeep(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body keepBody
		if err := decodeJSON(w, r, &body); err != nil {
			fail(w, r, err)
			return
		}
		file, err := lib.SetKeep(r.Context(), r.PathValue("id"), library.Keep(body.Keep))
		if err != nil {
			fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, file)
	}
}

func filesDelete(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := lib.Delete(r.Context(), r.PathValue("id")); err != nil {
			fail(w, r, err)
			return
		}
		noStore(w)
		w.WriteHeader(http.StatusNoContent)
	}
}

type settingsResponse struct {
	DefaultKeep  library.Keep `json:"defaultKeep"`
	MaxFileBytes int64        `json:"maxFileBytes"`
	TotalBytes   int64        `json:"totalBytes"`
	UsedBytes    int64        `json:"usedBytes"`
	Now          int64        `json:"now"`
	Sharing      bool         `json:"sharing"`
}

func readSettings(r *http.Request, lib *library.Library) (settingsResponse, error) {
	keep, err := lib.DefaultKeep(r.Context())
	if err != nil {
		return settingsResponse{}, err
	}
	used, err := lib.Used(r.Context())
	if err != nil {
		return settingsResponse{}, err
	}
	limits := lib.Limits()
	return settingsResponse{
		DefaultKeep:  keep,
		MaxFileBytes: limits.MaxFile,
		TotalBytes:   limits.Total,
		UsedBytes:    used,
		Now:          lib.Now(),
		Sharing:      lib.Sharing(),
	}, nil
}

func settingsGet(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		settings, err := readSettings(r, lib)
		if err != nil {
			fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, settings)
	}
}

type defaultKeepBody struct {
	DefaultKeep string `json:"defaultKeep"`
}

func settingsPatch(lib *library.Library) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body defaultKeepBody
		if err := decodeJSON(w, r, &body); err != nil {
			fail(w, r, err)
			return
		}
		if err := lib.SetDefaultKeep(r.Context(), library.Keep(body.DefaultKeep)); err != nil {
			fail(w, r, err)
			return
		}
		settings, err := readSettings(r, lib)
		if err != nil {
			fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, settings)
	}
}

type errorBody struct {
	Error string `json:"error"`
}

// fail maps an error to a status and a short machine-readable code. Unexpected errors are logged
// without the request body and answered with a bare internal code.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusInternalServerError, "internal"
	switch {
	case errors.Is(err, library.ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, library.ErrTooLarge):
		status, code = http.StatusRequestEntityTooLarge, "too_large"
	case errors.Is(err, library.ErrFull):
		status, code = http.StatusInsufficientStorage, "full"
	case errors.Is(err, library.ErrInvalidName):
		status, code = http.StatusBadRequest, "bad_name"
	case errors.Is(err, library.ErrInvalidKeep):
		status, code = http.StatusBadRequest, "bad_keep"
	case errors.Is(err, errBadRequest):
		status, code = http.StatusBadRequest, "bad_request"
	case errors.Is(err, library.ErrSharingOff):
		status, code = http.StatusServiceUnavailable, "not_configured"
	case errors.Is(err, library.ErrNoShare):
		status, code = http.StatusNotFound, "not_shared"
	case errors.Is(err, library.ErrBadPassword):
		status, code = http.StatusBadRequest, "bad_password"
	case errors.Is(err, share.ErrWorker):
		status, code = http.StatusBadGateway, "worker_error"
	case isTimeout(err):
		status, code = http.StatusRequestTimeout, "timeout"
	}
	if status == http.StatusInternalServerError {
		slog.Error("files api", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	writeJSON(w, status, errorBody{Error: code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	noStore(w)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%w: %w", errBadRequest, err)
	}
	if dec.More() {
		return fmt.Errorf("%w: trailing data", errBadRequest)
	}
	return nil
}

// bodyError keeps a cancelled or timed-out request's error, and treats any other unreadable body
// as bad input.
func bodyError(err error) error {
	if isTimeout(err) {
		return err
	}
	return fmt.Errorf("%w: %w", errBadRequest, err)
}

// isTimeout reports whether err is a cancelled request or a deadline that ran out. A connection's
// read deadline comes back as a net error wrapping os.ErrDeadlineExceeded, not as a context error.
func isTimeout(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// contentDisposition builds the download header: an ASCII fallback and the RFC 5987 percent-encoded
// UTF-8 form, so a phone saves the file under the name the person gave it.
func contentDisposition(name string) string {
	var fallback, encoded strings.Builder
	for _, r := range name {
		if r >= 0x20 && r < 0x7f && r != '"' && r != '\\' {
			fallback.WriteRune(r)
		} else {
			fallback.WriteByte('_')
		}
	}
	for i := range len(name) {
		if c := name[i]; attrChar(c) {
			encoded.WriteByte(c)
		} else {
			fmt.Fprintf(&encoded, "%%%02X", c)
		}
	}
	return `attachment; filename="` + fallback.String() + `"; filename*=UTF-8''` + encoded.String()
}

// attrChar is the set RFC 5987 allows unescaped in an ext-value.
func attrChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", c) >= 0
}

// slideBody slides the read deadline forward before each chunk of a request body.
type slideBody struct {
	r     io.ReadCloser
	slide func()
}

func (s *slideBody) Read(p []byte) (int, error) {
	s.slide()
	return s.r.Read(p)
}

func (s *slideBody) Close() error { return s.r.Close() }

// slideWriter slides the write deadline forward before each chunk of a response body.
type slideWriter struct {
	w     http.ResponseWriter
	slide func()
}

func (s *slideWriter) Header() http.Header         { return s.w.Header() }
func (s *slideWriter) WriteHeader(code int)        { s.w.WriteHeader(code) }
func (s *slideWriter) Write(p []byte) (int, error) { s.slide(); return s.w.Write(p) }
