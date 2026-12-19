package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"alceacore.ru/alceamesh/internal/coordinator"
)

func TestPeersAreSyncedOnEnrollAndRevoke(t *testing.T) {
	registry, err := coordinator.NewRegistry(coordinator.NewMemoryStore(), coordinator.Options{
		Pool:        "10.0.0.0/24",
		PresenceTTL: 60 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}

	var mu sync.Mutex
	synced := 0
	server := httptest.NewServer((&Server{
		Registry:  registry,
		AdminKey:  testAdminKey,
		Version:   "test",
		SyncPeers: func() { mu.Lock(); synced++; mu.Unlock() },
	}).Handler())
	defer server.Close()

	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return synced
	}

	_, data := doJSON(t, http.MethodPost, server.URL+"/v1/tokens", testAdminKey, map[string]any{})
	var tokenOut struct {
		Token coordinator.Token `json:"token"`
	}
	if err := json.Unmarshal(data, &tokenOut); err != nil {
		t.Fatalf("decode token: %v", err)
	}

	resp, body := doJSON(t, http.MethodPost, server.URL+"/v1/enroll", "",
		map[string]string{"token": tokenOut.Token.Value, "name": "Alice"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("enroll status = %d body = %s", resp.StatusCode, body)
	}
	if count() != 1 {
		t.Errorf("enroll must request a peer sync, calls = %d", count())
	}

	_, data = doJSON(t, http.MethodGet, server.URL+"/v1/devices", testAdminKey, nil)
	var listOut struct {
		Devices []coordinator.DeviceView `json:"devices"`
	}
	if err := json.Unmarshal(data, &listOut); err != nil {
		t.Fatalf("decode devices: %v", err)
	}
	if len(listOut.Devices) != 1 {
		t.Fatalf("devices = %+v", listOut.Devices)
	}
	id := listOut.Devices[0].ID

	resp, body = doJSON(t, http.MethodPost, server.URL+"/v1/devices/"+id+"/revoke", testAdminKey, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke status = %d body = %s", resp.StatusCode, body)
	}
	if count() != 2 {
		t.Errorf("revoke must request a peer sync, calls = %d", count())
	}

	resp, body = doJSON(t, http.MethodDelete, server.URL+"/v1/devices/"+id, testAdminKey, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d body = %s", resp.StatusCode, body)
	}
	if count() != 3 {
		t.Errorf("delete must request a peer sync, calls = %d", count())
	}
}
