package api

import (
	_ "embed"
	"net/http"
	"strings"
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
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self'; connect-src 'self'")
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
	Version       string             `json:"version"`
	UptimeSeconds int64              `json:"uptimeSeconds"`
	LegacyMode    bool               `json:"legacyMode"`
	NetworkName   string             `json:"networkName"`
	Interface     string             `json:"interface"`
	Pool          string             `json:"pool"`
	Devices       int                `json:"devices"`
	Online        int                `json:"online"`
	Available     int                `json:"available"`
	Pending       int                `json:"pending"`
	Invites       int                `json:"invites"`
	ActiveInvites int                `json:"activeInvites"`
	Configs       []networkConfig    `json:"configs"`
	Interfaces    []interfaceSummary `json:"interfaces"`
}

type interfaceSummary struct {
	Name      string `json:"name"`
	PeerCount int    `json:"peerCount"`
}

type networkConfig struct {
	Interface   string `json:"interface"`
	Name        string `json:"name"`
	DeviceID    string `json:"deviceId"`
	MeshIP      string `json:"meshIp"`
	Platform    string `json:"platform"`
	Online      bool   `json:"online"`
	Available   bool   `json:"available"`
	Revoked     bool   `json:"revoked"`
	InInterface bool   `json:"inInterface"`
}

func (s *Server) handleNetwork(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	summary := networkSummary{
		Version:     s.Version,
		LegacyMode:  !s.RequireSignature,
		NetworkName: s.NetworkName,
		Interface:   s.WireGuardInterface,
		Pool:        s.Pool,
	}
	if !s.StartedAt.IsZero() {
		summary.UptimeSeconds = int64(s.now().Sub(s.StartedAt).Seconds())
	}

	owner := make(map[string]string)
	var interfaces []interfaceSummary
	if s.Interfaces != nil {
		if list, err := s.Interfaces(); err == nil {
			for _, item := range list {
				interfaces = append(interfaces, interfaceSummary{Name: item.Name, PeerCount: item.PeerCount})
				for _, key := range item.Keys {
					owner[strings.ToLower(strings.TrimSpace(key))] = item.Name
				}
			}
		}
	}
	summary.Interfaces = interfaces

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
		key := strings.ToLower(strings.TrimSpace(device.PublicKey))
		summary.Configs = append(summary.Configs, networkConfig{
			Interface:   owner[key],
			Name:        device.Name,
			DeviceID:    device.ID,
			MeshIP:      device.MeshIP,
			Platform:    device.Platform,
			Online:      device.Online,
			Available:   device.Available,
			Revoked:     device.Revoked(),
			InInterface: owner[key] != "",
		})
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
