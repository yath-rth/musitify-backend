package handler

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"musitify/internal/model"
	"musitify/internal/service"
)

// maxLibraryBody bounds library request bodies (bootstrap can be large).
const maxLibraryBody = 10 << 20

type library struct {
	svc service.Service
}

// registerLibrary wires the sync and actions endpoints onto mux, each
// wrapped with protect so they run with an authenticated identity.
func registerLibrary(mux *http.ServeMux, protect func(http.HandlerFunc) http.Handler, svc service.Service) {
	l := &library{svc: svc}
	mux.Handle("POST /sync/bootstrap", protect(l.bootstrap))
	mux.Handle("GET /sync", protect(l.fetchLibrary))
	mux.Handle("POST /actions", protect(l.pushActions))
	mux.Handle("GET /actions", protect(l.fetchActions))
}

func (l *library) bootstrap(w http.ResponseWriter, r *http.Request) {
	var req model.BootstrapRequest
	if !libDecode(w, r, &req) {
		return
	}
	id := identity(r)
	req.DeviceID = id.DeviceID // the token, not the body, identifies the device
	if err := l.svc.Bootstrap(r.Context(), id.UserID, req); err != nil {
		switch {
		case errors.Is(err, service.ErrInvalid):
			writeText(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, service.ErrConflict):
			writeText(w, http.StatusConflict, err.Error())
		default:
			log.Printf("bootstrap: %v", err)
			writeText(w, http.StatusInternalServerError, "Error while saving library")
		}
		return
	}
	writeText(w, http.StatusOK, "Sync BootStrap Success")
}

func (l *library) fetchLibrary(w http.ResponseWriter, r *http.Request) {
	res, err := l.svc.FetchLibrary(r.Context(), identity(r).UserID)
	if err != nil {
		log.Printf("fetch library: %v", err)
		writeText(w, http.StatusInternalServerError, "Error while fetching library")
		return
	}
	libJSON(w, res)
}

func (l *library) pushActions(w http.ResponseWriter, r *http.Request) {
	var req model.PushActionsRequest
	if !libDecode(w, r, &req) {
		return
	}
	id := identity(r)
	req.DeviceID = id.DeviceID // the token, not the body, identifies the device
	if err := l.svc.PushActions(r.Context(), id.UserID, req); err != nil {
		if errors.Is(err, service.ErrInvalid) {
			writeText(w, http.StatusBadRequest, err.Error())
			return
		}
		log.Printf("push actions: %v", err)
		writeText(w, http.StatusInternalServerError, "Error while saving actions")
		return
	}
	writeText(w, http.StatusOK, "Saved successfully")
}

func (l *library) fetchActions(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("lastFetchedActionId")
	if raw == "" {
		writeText(w, http.StatusBadRequest, "missing lastFetchedActionId")
		return
	}
	afterID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || afterID < 0 {
		writeText(w, http.StatusBadRequest, "invalid lastFetchedActionId")
		return
	}
	limit := 0
	if q := r.URL.Query(); q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > service.MaxFetchLimit {
			writeText(w, http.StatusBadRequest, "invalid limit (must be 1-"+strconv.Itoa(service.MaxFetchLimit)+")")
			return
		}
	}
	res, err := l.svc.FetchActions(r.Context(), identity(r).UserID, afterID, limit)
	if err != nil {
		log.Printf("fetch actions: %v", err)
		writeText(w, http.StatusInternalServerError, "Error while fetching actions")
		return
	}
	libJSON(w, res)
}

// libDecode decodes a size-limited JSON body into dst, writing a 400 or 413
// text response and returning false on failure.
func libDecode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxLibraryBody)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeText(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeText(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		}
		return false
	}
	return true
}

// libJSON writes v as a 200 application/json response without a trailing newline.
func libJSON(w http.ResponseWriter, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		log.Printf("handler: encode response: %v", err)
		writeText(w, http.StatusInternalServerError, "internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(b); err != nil {
		log.Printf("handler: write response: %v", err)
	}
}

// writeText writes a plain-text response with no trailing newline.
func writeText(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write([]byte(msg)); err != nil {
		log.Printf("handler: write response: %v", err)
	}
}
