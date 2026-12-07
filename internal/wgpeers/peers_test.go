package wgpeers

import (
	"strings"
	"testing"
)

func inSubnet(peer Peer, subnet string) bool {
	for _, allowed := range peer.AllowedIPs {
		if strings.HasPrefix(strings.TrimSpace(allowed), subnet) {
			return true
		}
	}
	return false
}

func TestPlanAddsUpdatesAndRemoves(t *testing.T) {
	current := []Peer{
		{PublicKey: "same", AllowedIPs: []string{"10.77.0.5/32"}},
		{PublicKey: "changes", PresharedKey: "old", AllowedIPs: []string{"10.77.0.6/32"}},
		{PublicKey: "gone", AllowedIPs: []string{"10.77.0.7/32"}},
		{PublicKey: "foreign", AllowedIPs: []string{"192.168.1.7/32"}},
	}
	desired := []Peer{
		{PublicKey: "same", AllowedIPs: []string{"10.77.0.5/32"}},
		{PublicKey: "changes", PresharedKey: "new", AllowedIPs: []string{"10.77.0.6/32"}},
		{PublicKey: "fresh", AllowedIPs: []string{"10.77.0.8/32"}},
	}

	changes := Plan(current, desired, func(peer Peer) bool { return inSubnet(peer, "10.77.0.") })

	if len(changes) != 3 {
		t.Fatalf("changes = %d, want 3: %+v", len(changes), changes)
	}
	if changes[0].Action != ActionUpdate || changes[0].Peer.PublicKey != "changes" {
		t.Errorf("the update must come first: %+v", changes[0])
	}
	if !strings.Contains(changes[0].Detail, "общий ключ") {
		t.Errorf("the reason must mention the preshared key: %q", changes[0].Detail)
	}
	if changes[1].Action != ActionAdd || changes[1].Peer.PublicKey != "fresh" {
		t.Errorf("the new peer must be added: %+v", changes[1])
	}
	if changes[2].Action != ActionRemove || changes[2].Peer.PublicKey != "gone" {
		t.Errorf("the lost peer must be removed: %+v", changes[2])
	}
	for _, change := range changes {
		if change.Peer.PublicKey == "foreign" {
			t.Error("a peer outside our subnet must never be touched")
		}
	}
}

func TestPlanIsIdempotent(t *testing.T) {
	peers := []Peer{
		{PublicKey: "one", AllowedIPs: []string{"10.77.0.5/32"}},
		{PublicKey: "two", PresharedKey: "psk", AllowedIPs: []string{"10.77.0.6/32"}},
	}
	if changes := Plan(peers, peers, nil); len(changes) != 0 {
		t.Errorf("a second run must change nothing: %+v", changes)
	}
}

func TestPlanIgnoresAddressOrder(t *testing.T) {
	current := []Peer{{PublicKey: "one", AllowedIPs: []string{"10.77.0.5/32", "fd00::5/128"}}}
	desired := []Peer{{PublicKey: "one", AllowedIPs: []string{"fd00::5/128", "10.77.0.5/32"}}}
	if changes := Plan(current, desired, nil); len(changes) != 0 {
		t.Errorf("the same addresses in another order must not count as a change: %+v", changes)
	}
}

func TestPlanSkipsPeersWithoutAKey(t *testing.T) {
	changes := Plan(nil, []Peer{{AllowedIPs: []string{"10.77.0.5/32"}}}, nil)
	if len(changes) != 0 {
		t.Errorf("a peer without a public key must be ignored: %+v", changes)
	}
}

func TestSyncKeepsForeignPeers(t *testing.T) {
	manager := NewMemory()
	if err := manager.Add(Peer{PublicKey: "foreign", AllowedIPs: []string{"192.168.1.7/32"}}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := manager.Add(Peer{PublicKey: "old", AllowedIPs: []string{"10.77.0.9/32"}}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	desired := []Peer{{PublicKey: "new", AllowedIPs: []string{"10.77.0.10/32"}}}
	changes, err := Sync(manager, desired, func(peer Peer) bool { return inSubnet(peer, "10.77.0.") }, false)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if len(changes) != 2 {
		t.Errorf("changes = %+v, want one add and one remove", changes)
	}

	peers, err := manager.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	keys := map[string]bool{}
	for _, peer := range peers {
		keys[peer.PublicKey] = true
	}
	if !keys["foreign"] || !keys["new"] || keys["old"] {
		t.Errorf("interface state = %v, want the foreign peer kept and the old one removed", keys)
	}
}

func TestSyncDryRunChangesNothing(t *testing.T) {
	manager := NewMemory()
	if err := manager.Add(Peer{PublicKey: "old", AllowedIPs: []string{"10.77.0.9/32"}}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	changes, err := Sync(manager, nil, func(peer Peer) bool { return true }, true)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if len(changes) != 1 || changes[0].Action != ActionRemove {
		t.Fatalf("dry run must report the change: %+v", changes)
	}
	peers, err := manager.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(peers) != 1 {
		t.Errorf("a dry run must not touch the interface, %d peers left", len(peers))
	}
}

func TestApplyReportsFailures(t *testing.T) {
	manager := NewMemory()
	if err := Apply(manager, []Change{{Action: "explode", Peer: Peer{PublicKey: "x"}}}); err == nil {
		t.Error("an unknown action must be reported")
	}
}
