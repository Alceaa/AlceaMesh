package api

import (
	_ "embed"
	"net/http"
)

const (
	adminPagePath = "GET /admin"
	auditPath     = "GET /v1/audit"
	networkPath   = "GET /v1/network"
	defaultAuditN = 200
	maxAuditN     = 1000
)

//go:embed admin.html
var adminPage []byte

func (s *Server) handleAdminPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'")
	_, _ = w.Write(adminPage)
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	count := queryInt(r, "limit", defaultAuditN)
	if count <= 0 || count > maxAuditN {
		count = defaultAuditN
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": s.Audit.Recent(count)})
}

type networkSummary struct {
	Version       string `json:"version"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
	LegacyMode    bool   `json:"legacyMode"`
	Pool          string `json:"pool"`
	Devices       int    `json:"devices"`
	Online        int    `json:"online"`
	Available     int    `json:"available"`
	Pending       int    `json:"pending"`
	Invites       int    `json:"invites"`
	ActiveInvites int    `json:"activeInvites"`
}

func (s *Server) handleNetwork(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	summary := networkSummary{
		Version:    s.Version,
		LegacyMode: !s.RequireSignature,
		Pool:       s.Pool,
	}
	if !s.StartedAt.IsZero() {
		summary.UptimeSeconds = int64(s.now().Sub(s.StartedAt).Seconds())
	}

	devices, err := s.Registry.Devices()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	for _, device := range devices {
		summary.Devices++
		if device.Online {
			summary.Online++
		}
		if device.Available {
			summary.Available++
		}
		if device.Attachable() {
			summary.Pending++
		}
	}

	invites, err := s.Registry.Invites()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	now := s.now()
	for _, invitation := range invites {
		summary.Invites++
		if !invitation.Revoked() && !invitation.Expired(now) && !invitation.Exhausted() {
			summary.ActiveInvites++
		}
	}

	writeJSON(w, http.StatusOK, summary)
}

func queryInt(r *http.Request, name string, fallback int) int {
	value := r.URL.Query().Get(name)
	if value == "" {
		return fallback
	}
	number := 0
	for _, symbol := range value {
		if symbol < '0' || symbol > '9' {
			return fallback
		}
		number = number*10 + int(symbol-'0')
		if number > maxAuditN*10 {
			return fallback
		}
	}
	return number
}
