package wgpeers

import (
	"fmt"
	"net"
	"sort"
	"strings"

	"golang.zx2c4.com/wireguard/wgctrl"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

var _ Manager = (*WgCtrl)(nil)

type WgCtrl struct {
	client *wgctrl.Client
	iface  string
}

func NewWgCtrl(iface string, port int) (*WgCtrl, error) {
	if strings.TrimSpace(iface) == "" {
		return nil, fmt.Errorf("wgpeers: interface name is required")
	}
	client, err := wgctrl.New()
	if err != nil {
		return nil, fmt.Errorf("wgpeers: cannot talk to WireGuard (%w): нужен установленный wireguard и права администратора", err)
	}

	manager := &WgCtrl{client: client, iface: strings.TrimSpace(iface)}
	device, err := manager.device()
	if err != nil {
		client.Close()
		return nil, err
	}
	if port > 0 && device.ListenPort != port {
		if err := client.ConfigureDevice(manager.iface, wgtypes.Config{ListenPort: &port}); err != nil {
			client.Close()
			return nil, fmt.Errorf("wgpeers: set listen port on %q: %w", manager.iface, err)
		}
	}
	return manager, nil
}

func (g *WgCtrl) Close() error {
	if g == nil || g.client == nil {
		return nil
	}
	return g.client.Close()
}

func (g *WgCtrl) Interface() string {
	return g.iface
}

func (g *WgCtrl) PublicKey() (string, error) {
	device, err := g.device()
	if err != nil {
		return "", err
	}
	if device.PublicKey == (wgtypes.Key{}) {
		return "", fmt.Errorf("wgpeers: у интерфейса %q нет публичного ключа", g.iface)
	}
	return device.PublicKey.String(), nil
}

func ListInterfaces() ([]Interface, error) {
	client, err := wgctrl.New()
	if err != nil {
		return nil, fmt.Errorf("wgpeers: cannot list interfaces (%w): нужны права администратора", err)
	}
	defer client.Close()

	devices, err := client.Devices()
	if err != nil {
		return nil, fmt.Errorf("wgpeers: list interfaces: %w", err)
	}
	out := make([]Interface, 0, len(devices))
	for _, device := range devices {
		keys := make([]string, 0, len(device.Peers))
		for _, peer := range device.Peers {
			keys = append(keys, peer.PublicKey.String())
		}
		out = append(out, Interface{Name: device.Name, Peers: keys})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (g *WgCtrl) device() (*wgtypes.Device, error) {
	device, err := g.client.Device(g.iface)
	if err != nil {
		return nil, fmt.Errorf("wgpeers: interface %q недоступен: %w", g.iface, err)
	}
	return device, nil
}

func (g *WgCtrl) List() ([]Peer, error) {
	device, err := g.device()
	if err != nil {
		return nil, err
	}
	peers := make([]Peer, 0, len(device.Peers))
	for _, peer := range device.Peers {
		item := Peer{PublicKey: peer.PublicKey.String()}
		if peer.PresharedKey != (wgtypes.Key{}) {
			item.PresharedKey = peer.PresharedKey.String()
		}
		for _, prefix := range peer.AllowedIPs {
			item.AllowedIPs = append(item.AllowedIPs, prefix.String())
		}
		peers = append(peers, item)
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].PublicKey < peers[j].PublicKey })
	return peers, nil
}

func (g *WgCtrl) Add(peer Peer) error {
	return g.apply(peer)
}

func (g *WgCtrl) Update(peer Peer) error {
	return g.apply(peer)
}

func (g *WgCtrl) Remove(publicKey string) error {
	key, err := wgtypes.ParseKey(strings.TrimSpace(publicKey))
	if err != nil {
		return fmt.Errorf("wgpeers: разбор публичного ключа: %w", err)
	}
	err = g.client.ConfigureDevice(g.iface, wgtypes.Config{
		Peers: []wgtypes.PeerConfig{{PublicKey: key, Remove: true}},
	})
	if err != nil {
		return fmt.Errorf("wgpeers: удаление пира с %q: %w", g.iface, err)
	}
	return nil
}

func (g *WgCtrl) apply(peer Peer) error {
	config, err := toPeerConfig(peer)
	if err != nil {
		return err
	}
	if err := g.client.ConfigureDevice(g.iface, wgtypes.Config{Peers: []wgtypes.PeerConfig{*config}}); err != nil {
		return fmt.Errorf("wgpeers: настройка пира на %q: %w", g.iface, err)
	}
	return nil
}

func toPeerConfig(peer Peer) (*wgtypes.PeerConfig, error) {
	key, err := wgtypes.ParseKey(strings.TrimSpace(peer.PublicKey))
	if err != nil {
		return nil, fmt.Errorf("wgpeers: разбор публичного ключа: %w", err)
	}
	config := &wgtypes.PeerConfig{PublicKey: key, ReplaceAllowedIPs: true, UpdateOnly: false}

	preshared := wgtypes.Key{}
	if value := strings.TrimSpace(peer.PresharedKey); value != "" {
		parsed, err := wgtypes.ParseKey(value)
		if err != nil {
			return nil, fmt.Errorf("wgpeers: разбор общего ключа: %w", err)
		}
		preshared = parsed
	}
	config.PresharedKey = &preshared
	for _, allowed := range peer.AllowedIPs {
		_, network, err := net.ParseCIDR(strings.TrimSpace(allowed))
		if err != nil {
			return nil, fmt.Errorf("wgpeers: адрес %q: %w", allowed, err)
		}
		config.AllowedIPs = append(config.AllowedIPs, *network)
	}
	if len(config.AllowedIPs) == 0 {
		return nil, fmt.Errorf("wgpeers: у пира %s нет адресов", shortKey(peer.PublicKey))
	}
	return config, nil
}
