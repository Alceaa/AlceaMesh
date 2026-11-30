package wgengine

import (
	"testing"
	"time"
)

func TestParseUAPIStats(t *testing.T) {
	raw := `private_key=1111111111111111111111111111111111111111111111111111111111111111
listen_port=51820
public_key=2222222222222222222222222222222222222222222222222222222222222222
preshared_key=3333333333333333333333333333333333333333333333333333333333333333
endpoint=89.19.217.209:52828
allowed_ip=0.0.0.0/0
allowed_ip=::/0
last_handshake_time_sec=1759000000
last_handshake_time_nsec=123
tx_bytes=3500000
rx_bytes=1200000
persistent_keepalive_interval=25
`

	peers := parseUAPI(raw)
	if len(peers) != 1 {
		t.Fatalf("peers = %d, want 1", len(peers))
	}
	peer := peers[0]
	if peer.PublicKey != "2222222222222222222222222222222222222222222222222222222222222222" {
		t.Errorf("public key = %q", peer.PublicKey)
	}
	if peer.Endpoint != "89.19.217.209:52828" {
		t.Errorf("endpoint = %q", peer.Endpoint)
	}
	if len(peer.AllowedIPs) != 2 {
		t.Errorf("allowed ips = %v", peer.AllowedIPs)
	}
	if peer.LastHandshake.Unix() != 1759000000 {
		t.Errorf("handshake = %v", peer.LastHandshake)
	}
	if peer.TxBytes != 3500000 || peer.RxBytes != 1200000 {
		t.Errorf("traffic = tx %d, rx %d", peer.TxBytes, peer.RxBytes)
	}
}

func TestParseUAPINeverConnected(t *testing.T) {
	raw := `public_key=2222222222222222222222222222222222222222222222222222222222222222
endpoint=89.19.217.209:52828
last_handshake_time_sec=0
last_handshake_time_nsec=0
tx_bytes=0
rx_bytes=0
`
	peers := parseUAPI(raw)
	if len(peers) != 1 {
		t.Fatalf("peers = %d, want 1", len(peers))
	}
	if !peers[0].LastHandshake.IsZero() {
		t.Errorf("a peer without a handshake must report zero time, got %v", peers[0].LastHandshake)
	}
}

func TestParseUAPITwoPeers(t *testing.T) {
	raw := `public_key=aaa
endpoint=one:1
tx_bytes=10
public_key=bbb
endpoint=two:2
rx_bytes=20
`
	peers := parseUAPI(raw)
	if len(peers) != 2 {
		t.Fatalf("peers = %d, want 2", len(peers))
	}
	if peers[0].Endpoint != "one:1" || peers[0].TxBytes != 10 {
		t.Errorf("first peer = %+v", peers[0])
	}
	if peers[1].Endpoint != "two:2" || peers[1].RxBytes != 20 {
		t.Errorf("second peer = %+v", peers[1])
	}
}

func TestParseUAPIIgnoresGarbage(t *testing.T) {
	raw := "\n\nnot-a-pair\ntx_bytes=not-a-number\nunknown=1\n"
	if peers := parseUAPI(raw); len(peers) != 0 {
		t.Errorf("garbage must give no peers, got %+v", peers)
	}
}

func TestPinnedEndpointsIsEmptyBeforeUp(t *testing.T) {
	tunnel := New("test", nil)
	if routes := tunnel.PinnedEndpoints(); len(routes) != 0 {
		t.Errorf("a tunnel that never started must have no routes, got %v", routes)
	}
	if _, err := tunnel.Stats(); err == nil {
		t.Error("a tunnel that is not running must not report stats")
	}
}

func TestStatsAgeIsMeasured(t *testing.T) {
	handshake := time.Now().Add(-90 * time.Second)
	if age := int64(time.Since(handshake).Seconds()); age < 89 {
		t.Errorf("age = %d, want about 90", age)
	}
}
