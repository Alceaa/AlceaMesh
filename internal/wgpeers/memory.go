package wgpeers

import (
	"sort"
	"strings"
	"sync"
)

type Memory struct {
	mu    sync.Mutex
	peers map[string]Peer
}

func NewMemory() *Memory {
	return &Memory{peers: make(map[string]Peer)}
}

func (m *Memory) List() ([]Peer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.peers))
	for key := range m.peers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	out := make([]Peer, 0, len(keys))
	for _, key := range keys {
		out = append(out, clone(m.peers[key]))
	}
	return out, nil
}

func (m *Memory) Add(peer Peer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.peers[strings.TrimSpace(peer.PublicKey)] = clone(peer)
	return nil
}

func (m *Memory) Update(peer Peer) error {
	return m.Add(peer)
}

func (m *Memory) Remove(publicKey string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.peers, strings.TrimSpace(publicKey))
	return nil
}

func clone(peer Peer) Peer {
	copied := Peer{PublicKey: peer.PublicKey, PresharedKey: peer.PresharedKey}
	copied.AllowedIPs = append([]string(nil), peer.AllowedIPs...)
	return copied
}
