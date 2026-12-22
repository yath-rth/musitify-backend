// Package handler holds the HTTP handlers (sync and actions endpoints).
package handler

import "net/http"

// Register wires all routes onto mux.
func Register(mux *http.ServeMux) {
	// TODO: POST /sync/bootstrap, GET /sync
	// TODO: GET /actions, POST /actions
}
