package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicJoinPageAndQRCode(t *testing.T) {
	_, registry, _, _ := newAuthServer(t, false)
	public := httptest.NewServer((&Server{
		Registry: registry,
		AdminKey: testAdminKey,
		Version:  "test",
	}).PublicHandler())
	defer public.Close()

	code := strings.Repeat("ab", 16)

	response, err := http.Get(public.URL + "/join/" + code)
	if err != nil {
		t.Fatalf("get join page: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("join page status = %d, want 200", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Errorf("join page content type = %q", contentType)
	}
	if !strings.Contains(string(body), "Приглашение в AlceaMesh") {
		t.Error("the join page must render the invitation card")
	}
	if strings.Contains(string(body), code) {
		t.Error("the code must not be embedded into the page on the server side")
	}

	qrResponse, err := http.Get(public.URL + "/join/" + code + "/qr.png")
	if err != nil {
		t.Fatalf("get qr: %v", err)
	}
	qrBody, _ := io.ReadAll(qrResponse.Body)
	qrResponse.Body.Close()
	if qrResponse.StatusCode != http.StatusOK {
		t.Fatalf("qr status = %d, want 200", qrResponse.StatusCode)
	}
	if contentType := qrResponse.Header.Get("Content-Type"); contentType != "image/png" {
		t.Errorf("qr content type = %q", contentType)
	}
	if !bytes.HasPrefix(qrBody, []byte{0x89, 'P', 'N', 'G'}) {
		t.Error("the qr response must be a PNG image")
	}

	for _, path := range []string{"/join/not-a-code", "/join/" + code + "/other.png"} {
		bad, err := http.Get(public.URL + path)
		if err != nil {
			t.Fatalf("get %s: %v", path, err)
		}
		bad.Body.Close()
		if bad.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, bad.StatusCode)
		}
	}
}

func TestCreateInviteReturnsTheLinkAndQR(t *testing.T) {
	server := newTestServer(t)

	resp, data := doJSON(t, http.MethodPost, server.URL+"/v1/invites", testAdminKey, map[string]any{"label": "Дима"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create invite status = %d, body = %s", resp.StatusCode, data)
	}
	var out struct {
		Code string `json:"code"`
		Link string `json:"link"`
		QR   string `json:"qr"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Code == "" {
		t.Fatal("the code must be returned once")
	}
	if !strings.HasSuffix(out.Link, "/join/"+out.Code) {
		t.Errorf("link = %q, want it to end with the code", out.Link)
	}
	if out.QR != out.Link+"/qr.png" {
		t.Errorf("qr = %q, want %q", out.QR, out.Link+"/qr.png")
	}
}

func TestPublicHandlerServesOnlyTheAllowedRoutes(t *testing.T) {
	_, registry, _, _ := newAuthServer(t, false)
	public := httptest.NewServer((&Server{
		Registry: registry,
		AdminKey: testAdminKey,
		Version:  "test",
	}).PublicHandler())
	defer public.Close()

	for _, path := range []string{"/v1/ping", "/v1/version"} {
		response, err := http.Get(public.URL + path)
		if err != nil {
			t.Fatalf("get %s: %v", path, err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Errorf("%s must stay public: status = %d", path, response.StatusCode)
		}
	}

	closed := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/peers"},
		{http.MethodGet, "/v1/devices"},
		{http.MethodPost, "/v1/presence"},
		{http.MethodPost, "/v1/signal"},
		{http.MethodGet, "/v1/tokens"},
		{http.MethodGet, "/v1/invites"},
		{http.MethodPost, "/v1/claim"},
		{http.MethodGet, "/admin"},
		{http.MethodGet, "/v1/audit"},
		{http.MethodGet, "/v1/network"},
	}
	for _, item := range closed {
		request, err := http.NewRequest(item.method, public.URL+item.path, nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		request.Header.Set("Authorization", "Bearer "+testAdminKey)
		status, payload := send(t, request)
		if status != http.StatusNotFound {
			t.Errorf("%s %s must be closed to the world: status = %d, payload = %v", item.method, item.path, status, payload)
		}
		if payload["reason"] != "not_public" {
			t.Errorf("%s %s: reason = %v", item.method, item.path, payload["reason"])
		}
	}

	request, err := http.NewRequest(http.MethodPost, public.URL+"/v1/enroll", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	status, _ := send(t, request)
	if status == http.StatusNotFound {
		t.Error("enrollment must stay reachable on the public listener")
	}
}
