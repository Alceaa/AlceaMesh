package wgengine

import (
	"strconv"
	"strings"
	"time"
)

type PeerStats struct {
	PublicKey     string
	Endpoint      string
	AllowedIPs    []string
	LastHandshake time.Time
	TxBytes       int64
	RxBytes       int64
}

func parseUAPI(raw string) []PeerStats {
	var (
		peers   []PeerStats
		current *PeerStats
	)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "public_key":
			peers = append(peers, PeerStats{PublicKey: value})
			current = &peers[len(peers)-1]
		case "endpoint":
			if current != nil {
				current.Endpoint = value
			}
		case "allowed_ip":
			if current != nil {
				current.AllowedIPs = append(current.AllowedIPs, value)
			}
		case "last_handshake_time_sec":
			if current == nil {
				continue
			}
			if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
				current.LastHandshake = time.Unix(seconds, 0)
			}
		case "tx_bytes":
			if current != nil {
				if bytes, err := strconv.ParseInt(value, 10, 64); err == nil {
					current.TxBytes = bytes
				}
			}
		case "rx_bytes":
			if current != nil {
				if bytes, err := strconv.ParseInt(value, 10, 64); err == nil {
					current.RxBytes = bytes
				}
			}
		}
	}
	return peers
}
