package api

import (
	_ "embed"
	"net/http"
	"strings"

	"rsc.io/qr"
)

const (
	joinPagePath = "GET /join/{code}"
	joinQRPath   = "GET /join/{code}/qr.png"
)

//go:embed join.html
var joinPage []byte

func (s *Server) handleJoinPage(w http.ResponseWriter, r *http.Request) {
	if joinCode(r) == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy",
		"default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self' data:; connect-src 'none'")
	_, _ = w.Write(joinPage)
}

func (s *Server) handleJoinQR(w http.ResponseWriter, r *http.Request) {
	code := joinCode(r)
	if code == "" {
		http.NotFound(w, r)
		return
	}
	code2, err := qr.Encode(s.joinLink(code), qr.M)
	if err != nil {
		http.Error(w, "cannot build the QR code", http.StatusInternalServerError)
		return
	}
	png := code2.PNG()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(png)
}

func joinCode(r *http.Request) string {
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	if code == "" {
		return ""
	}
	for _, symbol := range code {
		if (symbol < '0' || symbol > '9') && (symbol < 'a' || symbol > 'f') {
			return ""
		}
	}
	return code
}

func (s *Server) joinLink(code string) string {
	return strings.TrimRight(s.publicURL(), "/") + "/join/" + code
}

func (s *Server) publicURL() string {
	if value := strings.TrimSpace(s.PublicURL); value != "" {
		return value
	}
	return defaultPublicURL
}
