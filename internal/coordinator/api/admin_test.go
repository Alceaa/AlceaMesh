package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"alceacore.ru/alceamesh/internal/audit"
	"alceacore.ru/alceamesh/internal/coordinator"
)

func newPanelServer(t *testing.T) (*httptest.Server, *coordinator.Registry, *audit.Logger) {
	t.Helper()
	registry, err := coordinator.NewRegistry(coordinator.NewMemoryStore(), coordinator.Options{
		Pool:        "10.0.0.0/24",
		PresenceTTL: 60 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	logger := audit.New(&strings.Builder{})
	server := httptest.NewServer((&Server{
		Registry:  registry,
		AdminKey:  testAdminKey,
		Version:   "test",
		Pool:      "10.0.0.0/24",
		Audit:     logger,
		StartedAt: time.Now().Add(-90 * time.Second),
	}).Handler())
	t.Cleanup(server.Close)
	return server, registry, logger
}

func TestAdminPageIsServed(t *testing.T) {
	server, _, _ := newPanelServer(t)

	response, err := http.Get(server.URL + "/admin")
	if err != nil {
		t.Fatalf("get /admin: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Errorf("content type = %q", contentType)
	}
	if cache := response.Header.Get("Cache-Control"); cache != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cache)
	}

	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	body := string(data)
	for _, marker := range []string{"управление сетью", "/v1/invites", "/v1/audit", "Приглашения"} {
		if !strings.Contains(body, marker) {
			t.Errorf("the page must contain %q", marker)
		}
	}
	if strings.Contains(body, "http://") || strings.Contains(body, "https://") {
		t.Error("the panel must not load anything from the outside")
	}
}

func TestPanelEndpointsNeedTheAdminKey(t *testing.T) {
	server, _, _ := newPanelServer(t)

	for _, path := range []string{"/v1/audit", "/v1/network"} {
		request, err := http.NewRequest(http.MethodGet, server.URL+path, nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		status, payload := send(t, request)
		if status != http.StatusUnauthorized {
			t.Errorf("%s without the key: status = %d, want 401", path, status)
		}
		if payload["reason"] != string(ReasonAdminRequired) {
			t.Errorf("%s: reason = %v, want %q", path, payload["reason"], ReasonAdminRequired)
		}
	}
}

func TestNetworkSummaryCounts(t *testing.T) {
	server, registry, logger := newPanelServer(t)

	if _, err := registry.Announce(coordinator.AnnounceRequest{PublicKey: "wg-one", Name: "ноутбук", Available: true}); err != nil {
		t.Fatalf("Announce: %v", err)
	}
	if _, err := registry.Announce(coordinator.AnnounceRequest{PublicKey: "wg-two", Name: "старый ПК"}); err != nil {
		t.Fatalf("Announce: %v", err)
	}
	if _, _, err := registry.CreateInvite("для Димы", "", 1, time.Hour); err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	logger.Log(audit.Entry{Event: "enroll", Result: "ok", DeviceName: "ноутбук"})

	request, err := http.NewRequest(http.MethodGet, server.URL+"/v1/network", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	request.Header.Set("Authorization", "Bearer "+testAdminKey)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}

	var summary networkSummary
	if err := json.NewDecoder(response.Body).Decode(&summary); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if summary.Devices != 2 {
		t.Errorf("devices = %d, want 2", summary.Devices)
	}
	if summary.Online != 2 {
		t.Errorf("online = %d, want 2 (both just announced)", summary.Online)
	}
	if summary.Available != 1 {
		t.Errorf("available = %d, want 1", summary.Available)
	}
	if summary.Pending != 2 {
		t.Errorf("pending = %d, want 2 (no signing key yet)", summary.Pending)
	}
	if summary.Invites != 1 || summary.ActiveInvites != 1 {
		t.Errorf("invites = %d, active = %d, want 1/1", summary.Invites, summary.ActiveInvites)
	}
	if !summary.LegacyMode {
		t.Error("legacy mode must be reported as on (RequireSignature is false here)")
	}
	if summary.Pool != "10.0.0.0/24" || summary.Version != "test" {
		t.Errorf("pool/version = %q/%q", summary.Pool, summary.Version)
	}
	if summary.UptimeSeconds < 80 {
		t.Errorf("uptime = %d, want about 90", summary.UptimeSeconds)
	}
}

func TestAuditEndpointReturnsHistory(t *testing.T) {
	server, _, logger := newPanelServer(t)

	logger.Log(audit.Entry{Event: "enroll", Result: "ok", DeviceName: "ноутбук"})
	logger.Log(audit.Entry{Event: "auth", Result: "deny", Reason: "bad_signature"})

	request, err := http.NewRequest(http.MethodGet, server.URL+"/v1/audit?limit=1", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	request.Header.Set("Authorization", "Bearer "+testAdminKey)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer response.Body.Close()

	var payload struct {
		Entries []audit.Entry `json:"entries"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Entries) != 1 {
		t.Fatalf("entries = %d, want 1 (limit)", len(payload.Entries))
	}
	if payload.Entries[0].Reason != "bad_signature" {
		t.Errorf("the newest entry must come first, got %+v", payload.Entries[0])
	}
}
