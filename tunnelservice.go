package main

import (
	"errors"
	"os"
	"strings"

	"alceacore.ru/alceamesh/internal/client"
	"alceacore.ru/alceamesh/internal/ipc"
	"alceacore.ru/alceamesh/internal/naming"
	"alceacore.ru/alceamesh/internal/settings"
	buildversion "alceacore.ru/alceamesh/internal/version"
	"alceacore.ru/alceamesh/internal/wgconf"
)

const networkName = "Alcea Private Network"

type TunnelService struct{}

func NewTunnelService() *TunnelService {
	return &TunnelService{}
}

type ConnectionStatus struct {
	Configured        bool     `json:"configured"`
	Running           bool     `json:"running"`
	Name              string   `json:"name"`
	Network           string   `json:"network"`
	Address           string   `json:"address"`
	Endpoint          string   `json:"endpoint"`
	Peers             int      `json:"peers"`
	ServiceUp         bool     `json:"serviceUp"`
	Message           string   `json:"message"`
	ServerRoutes      []string `json:"serverRoutes"`
	ServerRouteNeeded bool     `json:"serverRouteNeeded"`
	HasStats          bool     `json:"hasStats"`
	HandshakeAge      int64    `json:"handshakeAge"`
	RxBytes           int64    `json:"rxBytes"`
	TxBytes           int64    `json:"txBytes"`
	ServiceVersion    string   `json:"serviceVersion"`
	ServiceOutdated   bool     `json:"serviceOutdated"`
}

type ConfigSummary struct {
	Name       string   `json:"name"`
	Address    string   `json:"address"`
	Endpoint   string   `json:"endpoint"`
	PublicKey  string   `json:"publicKey"`
	AllowedIPs []string `json:"allowedIPs"`
}

func (s *TunnelService) Status() (ConnectionStatus, error) {
	stored, err := settings.Load()
	if err != nil {
		return ConnectionStatus{}, err
	}

	status := ConnectionStatus{
		Configured: strings.TrimSpace(stored.ConfigText) != "",
		Name:       displayName(stored),
		Network:    networkName,
	}
	if status.Configured {
		if config, err := wgconf.Parse([]byte(stored.ConfigText)); err == nil {
			status.Address = config.PrimaryAddress()
			status.Peers = len(config.Peers)
			if len(config.Peers) > 0 {
				status.Endpoint = config.Peers[0].Endpoint
			}
		}
	}

	conn, err := client.Dial()
	if err != nil {
		status.Message = serviceUnavailable
		return status, nil
	}
	defer conn.Close()
	status.ServiceUp = true

	result, err := conn.Status()
	if err != nil {
		status.Message = friendlyText(err, fallbackService)
		return status, nil
	}
	status.ServiceVersion = result.Version
	status.ServiceOutdated = result.Version != "" && result.Version != buildversion.String()

	address := ""
	if status.Configured {
		if config, err := wgconf.Parse([]byte(stored.ConfigText)); err == nil {
			address = config.PrimaryAddress()
		}
	}
	if tunnel, ok := runningTunnel(result.Tunnels, status.Name, address); ok {
		status.Running = true
		status.Name = tunnel.Name
		status.ServerRoutes = tunnel.EndpointRoutes
		status.ServerRouteNeeded = tunnel.ServerRouteNeeded
		if len(tunnel.Peers) > 0 {
			status.HasStats = tunnel.Peers[0].HasStats
			status.HandshakeAge = tunnel.Peers[0].HandshakeAge
			status.RxBytes = tunnel.Peers[0].RxBytes
			status.TxBytes = tunnel.Peers[0].TxBytes
		}
	}
	return status, nil
}

func runningTunnel(tunnels []ipc.TunnelInfo, name, address string) (ipc.TunnelInfo, bool) {
	for _, tunnel := range tunnels {
		if !tunnel.Running {
			continue
		}
		if tunnel.Name == name {
			return tunnel, true
		}
		if address != "" && carriesAddress(tunnel.Addresses, address) {
			return tunnel, true
		}
	}
	return ipc.TunnelInfo{}, false
}

func (s *TunnelService) Connect() error {
	stored, err := settings.Load()
	if err != nil {
		return friendlyError(err, fallbackSettings)
	}
	if strings.TrimSpace(stored.ConfigText) == "" {
		return errors.New("Сначала импортируйте конфигурацию.")
	}
	config, err := wgconf.Parse([]byte(stored.ConfigText))
	if err != nil {
		return errors.New("Сохранённая конфигурация повреждена. Импортируйте её заново.")
	}

	conn, err := dialDaemon()
	if err != nil {
		return err
	}
	defer conn.Close()

	_, err = conn.TunnelUp(ipc.TunnelUpParams{Name: displayName(stored), ConfigText: string(config.Marshal())})
	return friendlyError(err, fallbackService)
}

func (s *TunnelService) Disconnect() error {
	stored, err := settings.Load()
	if err != nil {
		return friendlyError(err, fallbackSettings)
	}
	return stopTunnel(stored)
}

func stopTunnel(stored *settings.Settings) error {
	conn, err := dialDaemon()
	if err != nil {
		return err
	}
	defer conn.Close()

	result, err := conn.Status()
	if err != nil {
		return friendlyError(err, fallbackService)
	}

	address := ""
	if config, err := wgconf.Parse([]byte(stored.ConfigText)); err == nil {
		address = config.PrimaryAddress()
	}
	name := displayName(stored)
	for _, tunnel := range result.Tunnels {
		if !tunnel.Running {
			continue
		}
		if tunnel.Name != name && (address == "" || !carriesAddress(tunnel.Addresses, address)) {
			continue
		}
		if err := conn.TunnelDown(tunnel.Name); err != nil {
			return friendlyError(err, fallbackService)
		}
	}
	return nil
}

func (s *TunnelService) Import() (ConfigSummary, error) {
	if appInstance == nil {
		return ConfigSummary{}, errors.New(fallbackWindow)
	}
	path, err := appInstance.Dialog.OpenFile().
		SetTitle("Import WireGuard configuration").
		AddFilter("WireGuard configuration", "*.conf").
		AddFilter("All files", "*").
		PromptForSingleSelection()
	if err != nil {
		return ConfigSummary{}, friendlyError(err, fallbackDialog)
	}
	if path == "" {
		return ConfigSummary{}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return ConfigSummary{}, friendlyError(err, fallbackFile)
	}
	return saveConfig(naming.TunnelFromPath(path), data)
}

func (s *TunnelService) Forget() error {
	stored, err := settings.Load()
	if err != nil {
		return friendlyError(err, fallbackSettings)
	}
	if err := stopTunnel(stored); err != nil {
		return err
	}
	stored.TunnelName = ""
	stored.ConfigText = ""
	return friendlyError(stored.Save(), fallbackSettings)
}

func (s *TunnelService) Config() (string, error) {
	stored, err := settings.Load()
	if err != nil {
		return "", friendlyError(err, fallbackSettings)
	}
	return strings.TrimSpace(stored.ConfigText), nil
}

func saveConfig(name string, data []byte) (ConfigSummary, error) {
	config, err := wgconf.Parse(data)
	if err != nil {
		return ConfigSummary{}, errors.New(wgconf.Explain(err))
	}

	stored, err := settings.Load()
	if err != nil {
		return ConfigSummary{}, friendlyError(err, fallbackSettings)
	}
	if err := stopTunnel(stored); err != nil {
		return ConfigSummary{}, err
	}
	stored.TunnelName = name
	stored.ConfigText = string(config.Marshal())
	if stored.DeviceName == "" {
		if host, err := os.Hostname(); err == nil {
			stored.DeviceName = host
		}
	}
	if err := stored.Save(); err != nil {
		return ConfigSummary{}, friendlyError(err, fallbackSettings)
	}
	return summarize(name, config), nil
}

func summarize(name string, config *wgconf.Config) ConfigSummary {
	summary := ConfigSummary{Name: name, Address: config.PrimaryAddress()}
	if key, err := config.PublicKey(); err == nil {
		summary.PublicKey = key
	}
	for _, peer := range config.Peers {
		if summary.Endpoint == "" && peer.Endpoint != "" {
			summary.Endpoint = peer.Endpoint
		}
		summary.AllowedIPs = append(summary.AllowedIPs, peer.AllowedIPs...)
	}
	return summary
}

func displayName(stored *settings.Settings) string {
	if name := strings.TrimSpace(stored.TunnelName); name != "" {
		return name
	}
	return "AlceaMesh"
}

func dialDaemon() (*client.Client, error) {
	conn, err := client.Dial()
	if err != nil {
		return nil, errors.New(serviceUnavailable)
	}
	return conn, nil
}
