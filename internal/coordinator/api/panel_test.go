package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"alceacore.ru/alceamesh/internal/coordinator"
)

func newPanelOnlyServer(t *testing.T) *httptest.Server {
	t.Helper()
	_, registry, _ := newPanelServer(t)
	server := httptest.NewServer((&Server{
		Registry: registry,
		AdminKey: testAdminKey,
		Version:  "test",
	}).PanelHandler())
	t.Cleanup(server.Close)
	return server
}

func TestPanelListenerServesThePageAndAdminRoutes(t *testing.T) {
	server := newPanelOnlyServer(t)

	response, err := http.Get(server.URL + "/admin")
	if err != nil {
		t.Fatalf("get /admin: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Errorf("/admin status = %d, want 200", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "text/html") {
		t.Errorf("content type = %q", contentType)
	}

	request, err := http.NewRequest(http.MethodGet, server.URL+"/v1/network", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	request.Header.Set("Authorization", "Bearer "+testAdminKey)
	httpResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer httpResponse.Body.Close()
	if httpResponse.StatusCode != http.StatusOK {
		t.Errorf("/v1/network status = %d, want 200", httpResponse.StatusCode)
	}
	var summary networkSummary
	if err := json.NewDecoder(httpResponse.Body).Decode(&summary); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if summary.Version != "test" {
		t.Errorf("version = %q", summary.Version)
	}
}

func TestPanelShowsConfigsAndDeletesInvitations(t *testing.T) {
	_, registry, _ := newPanelServer(t)
	server := httptest.NewServer((&Server{
		Registry:           registry,
		AdminKey:           testAdminKey,
		Version:            "test",
		NetworkName:        "Alcea Private Network",
		WireGuardInterface: "wg1",
		Pool:               "10.0.0.0/24",
		Interfaces: func() ([]InterfaceInfo, error) {
			return []InterfaceInfo{{Name: "wg1", PeerCount: 1, Keys: []string{"peer-key-1"}}}, nil
		},
	}).PanelHandler())
	defer server.Close()

	if _, err := registry.Announce(coordinator.AnnounceRequest{
		PublicKey: "peer-key-1",
		Name:      "ноутбук",
		MeshIP:    "10.0.0.5",
		Platform:  "windows",
	}); err != nil {
		t.Fatalf("Announce: %v", err)
	}

	invitation, _, err := registry.CreateInvite("Дима", "", 1, time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}
	if _, err := registry.RevokeInvite(invitation.ID); err != nil {
		t.Fatalf("RevokeInvite: %v", err)
	}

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
		t.Fatalf("/v1/network status = %d", response.StatusCode)
	}
	var summary networkSummary
	if err := json.NewDecoder(response.Body).Decode(&summary); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if summary.NetworkName != "Alcea Private Network" || summary.Interface != "wg1" {
		t.Errorf("network = %q, interface = %q", summary.NetworkName, summary.Interface)
	}
	if len(summary.Configs) != 1 {
		t.Fatalf("configs = %+v, want one", summary.Configs)
	}
	config := summary.Configs[0]
	if config.Name != "ноутбук" || config.MeshIP != "10.0.0.5" || config.Interface != "wg1" || !config.InInterface {
		t.Errorf("config = %+v", config)
	}

	deleteRequest, err := http.NewRequest(http.MethodDelete, server.URL+"/v1/invites/"+invitation.ID, nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	deleteRequest.Header.Set("Authorization", "Bearer "+testAdminKey)
	deleteResponse, err := http.DefaultClient.Do(deleteRequest)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	deleteResponse.Body.Close()
	if deleteResponse.StatusCode != http.StatusOK {
		t.Fatalf("delete invitation status = %d, want 200", deleteResponse.StatusCode)
	}
	invites, err := registry.Invites()
	if err != nil {
		t.Fatalf("Invites: %v", err)
	}
	if len(invites) != 0 {
		t.Errorf("invitations = %+v, want none", invites)
	}
}

func TestPanelListenerKeepsTheRestOfTheApiClosed(t *testing.T) {
	server := newPanelOnlyServer(t)

	closed := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/v1/presence"},
		{http.MethodGet, "/v1/peers"},
		{http.MethodPost, "/v1/enroll"},
		{http.MethodPost, "/v1/claim"},
		{http.MethodGet, "/v1/signal"},
		{http.MethodPost, "/v1/tokens"},
	}
	for _, item := range closed {
		request, err := http.NewRequest(item.method, server.URL+item.path, nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		request.Header.Set("Authorization", "Bearer "+testAdminKey)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("do %s %s: %v", item.method, item.path, err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s on the panel listener: status = %d, want 404", item.method, item.path, response.StatusCode)
		}
	}
}
