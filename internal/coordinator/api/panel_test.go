package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
