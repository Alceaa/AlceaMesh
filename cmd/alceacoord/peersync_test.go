package main

import (
	"testing"
	"time"

	"alceacore.ru/alceamesh/internal/coordinator"
	"alceacore.ru/alceamesh/internal/wgpeers"
)

func newPeerRegistry(t *testing.T) *coordinator.Registry {
	t.Helper()
	registry, err := coordinator.NewRegistry(coordinator.NewMemoryStore(), coordinator.Options{
		Pool:        "10.77.0.0/24",
		PresenceTTL: time.Minute,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	return registry
}

func peerKeys(t *testing.T, manager wgpeers.Manager) map[string]string {
	t.Helper()
	peers, err := manager.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	out := make(map[string]string, len(peers))
	for _, peer := range peers {
		out[peer.PublicKey] = peer.AllowedIPs[0]
	}
	return out
}

func TestPeerSyncAddsAndRemovesOurPeersOnly(t *testing.T) {
	registry := newPeerRegistry(t)
	manager := wgpeers.NewMemory()

	if err := manager.Add(wgpeers.Peer{PublicKey: "foreign", AllowedIPs: []string{"192.168.1.7/32"}}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	device, err := registry.Announce(coordinator.AnnounceRequest{PublicKey: "wg-key-one", Name: "ноутбук", MeshIP: "10.77.0.5"})
	if err != nil {
		t.Fatalf("Announce: %v", err)
	}

	scope, err := peerScope("10.77.0.0/24")
	if err != nil {
		t.Fatalf("peerScope: %v", err)
	}
	runPeerSync(manager, registry, scope, 0, false, nil)

	peers := peerKeys(t, manager)
	if len(peers) != 2 {
		t.Fatalf("peers = %v, want the foreign one plus our device", peers)
	}
	if peers["wg-key-one"] != "10.77.0.5/32" {
		t.Errorf("our peer address = %q, want the mesh address as /32", peers["wg-key-one"])
	}
	if _, ok := peers["foreign"]; !ok {
		t.Error("a foreign peer must survive the sync")
	}

	if _, err := registry.RevokeDevice(device.ID); err != nil {
		t.Fatalf("RevokeDevice: %v", err)
	}
	runPeerSync(manager, registry, scope, 0, false, nil)

	peers = peerKeys(t, manager)
	if len(peers) != 1 {
		t.Fatalf("peers = %v, want only the foreign one left", peers)
	}
	if _, ok := peers["foreign"]; !ok {
		t.Error("the foreign peer must still be there")
	}
}

func TestPeerSyncDryRunChangesNothing(t *testing.T) {
	registry := newPeerRegistry(t)
	manager := wgpeers.NewMemory()

	if _, err := registry.Announce(coordinator.AnnounceRequest{PublicKey: "wg-key-two", Name: "ПК", MeshIP: "10.77.0.6"}); err != nil {
		t.Fatalf("Announce: %v", err)
	}
	scope, err := peerScope("10.77.0.0/24")
	if err != nil {
		t.Fatalf("peerScope: %v", err)
	}

	runPeerSync(manager, registry, scope, 0, true, nil)
	if peers := peerKeys(t, manager); len(peers) != 0 {
		t.Errorf("a dry run must not add anything, got %v", peers)
	}
	runPeerSync(manager, registry, scope, 0, false, nil)
	if peers := peerKeys(t, manager); len(peers) != 1 {
		t.Errorf("the real run must add the peer, got %v", peers)
	}
	runPeerSync(manager, registry, scope, 0, false, nil)
	if peers := peerKeys(t, manager); len(peers) != 1 {
		t.Errorf("a repeated run must change nothing, got %v", peers)
	}
}

func TestPeerScopeCoversOnlyOurPool(t *testing.T) {
	scope, err := peerScope("10.77.0.0/24")
	if err != nil {
		t.Fatalf("peerScope: %v", err)
	}
	if !scope(wgpeers.Peer{AllowedIPs: []string{"10.77.0.9/32"}}) {
		t.Error("an address inside the pool must be ours")
	}
	if scope(wgpeers.Peer{AllowedIPs: []string{"10.66.66.9/32"}}) {
		t.Error("the old network must stay foreign")
	}
	if scope(wgpeers.Peer{AllowedIPs: []string{"192.168.1.9/32"}}) {
		t.Error("a local network must stay foreign")
	}
	if _, err := peerScope("не-подсеть"); err == nil {
		t.Error("a broken pool must be rejected")
	}
}

func TestPeerSyncReactsToWake(t *testing.T) {
	registry := newPeerRegistry(t)
	manager := wgpeers.NewMemory()
	scope, err := peerScope("10.77.0.0/24")
	if err != nil {
		t.Fatalf("peerScope: %v", err)
	}

	wake := make(chan struct{}, 1)
	runPeerSync(manager, registry, scope, 0, false, wake)

	if peers := peerKeys(t, manager); len(peers) != 0 {
		t.Fatalf("nothing is registered yet, got %v", peers)
	}

	if _, err := registry.Announce(coordinator.AnnounceRequest{PublicKey: "wg-key-wake", Name: "ПК", MeshIP: "10.77.0.7"}); err != nil {
		t.Fatalf("Announce: %v", err)
	}
	wake <- struct{}{}

	deadline := time.Now().Add(2 * time.Second)
	for {
		peers := peerKeys(t, manager)
		if len(peers) == 1 {
			if peers["wg-key-wake"] != "10.77.0.7/32" {
				t.Errorf("address = %q, want the mesh address as /32", peers["wg-key-wake"])
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the wake signal did not trigger a sync, peers = %v", peers)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
