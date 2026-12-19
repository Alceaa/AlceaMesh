package api

import (
	"net/http"

	"alceacore.ru/alceamesh/internal/audit"
)

func (s *Server) PanelHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(adminPagePath, s.handleAdminPage)
	mux.HandleFunc(auditPath, s.handleAudit)
	mux.HandleFunc(networkPath, s.handleNetwork)
	mux.HandleFunc("GET /v1/devices", s.withSignature(s.handleListDevices))
	mux.HandleFunc("DELETE /v1/devices/{id}", s.withSignature(s.handleDeleteDevice))
	mux.HandleFunc("POST /v1/devices/{id}/revoke", s.handleRevokeDevice)
	mux.HandleFunc("GET /v1/invites", s.handleListInvites)
	mux.HandleFunc("POST /v1/invites", s.handleCreateInvite)
	mux.HandleFunc("POST /v1/invites/{id}/revoke", s.handleRevokeInvite)
	mux.HandleFunc("DELETE /v1/invites/{id}", s.handleDeleteInvite)
	mux.HandleFunc(joinPagePath, s.handleJoinPage)
	mux.HandleFunc(joinQRPath, s.handleJoinQR)
	mux.HandleFunc("/", s.handlePanelUnknown)
	return mux
}

func (s *Server) handlePanelUnknown(w http.ResponseWriter, r *http.Request) {
	s.auditRequest(r, audit.Entry{Event: "panel", Result: "deny", Reason: "unknown_path", Detail: r.URL.Path})
	writeJSON(w, http.StatusNotFound, map[string]string{
		"error":  "страница управления не знает такого адреса",
		"reason": "not_found",
	})
}
