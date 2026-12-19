package main

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"alceacore.ru/alceamesh/internal/coordclient"
	"alceacore.ru/alceamesh/internal/coordinator/api"
	"alceacore.ru/alceamesh/internal/identity"
	"alceacore.ru/alceamesh/internal/settings"
	"alceacore.ru/alceamesh/internal/wgconf"
)

func TestJoinBuildsTheConfigFromTheServer(t *testing.T) {
	registry := newTestRegistry(t)
	_, code, err := registry.CreateInvite("новый", "", 1, time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}

	serverPrivate, err := wgconf.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("GeneratePrivateKey: %v", err)
	}
	serverPublic, err := wgconf.PublicKeyFrom(serverPrivate)
	if err != nil {
		t.Fatalf("PublicKeyFrom: %v", err)
	}

	server := httptest.NewServer((&api.Server{
		Registry:                 registry,
		Version:                  "test",
		Pool:                     "10.77.0.0/24",
		WireGuardServerPublicKey: serverPublic,
		WireGuardEndpoint:        "vps.example:52829",
		WireGuardMTU:             1420,
	}).Handler())
	defer server.Close()

	client, err := coordclient.NewClient(coordclient.Options{
		Endpoints: []coordclient.Endpoint{{Name: "test", BaseURL: server.URL}},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	key, err := identity.Generate()
	if err != nil {
		t.Fatalf("identity.Generate: %v", err)
	}

	stored := &settings.Settings{DeviceName: "ноутбук"}
	result, config, generated, err := joinWithInvite(client, stored, key, code)
	if err != nil {
		t.Fatalf("joinWithInvite: %v", err)
	}
	if !generated {
		t.Fatal("with no imported config the app must create its own keys")
	}
	if result.WireGuard == nil {
		t.Fatal("the coordinator must hand out the network settings")
	}
	if err := applyWireGuard(config, result.WireGuard); err != nil {
		t.Fatalf("applyWireGuard: %v", err)
	}

	if got := strings.Join(config.Interface.Address, ","); got != result.Device.MeshIP+"/32" {
		t.Errorf("address = %q, want the assigned mesh address as /32", got)
	}
	if len(config.Peers) != 1 {
		t.Fatalf("peers = %d, want one server peer", len(config.Peers))
	}
	peer := config.Peers[0]
	if peer.PublicKey != serverPublic {
		t.Errorf("server key = %q, want %q", peer.PublicKey, serverPublic)
	}
	if peer.Endpoint != "vps.example:52829" {
		t.Errorf("endpoint = %q", peer.Endpoint)
	}
	if len(peer.AllowedIPs) != 1 || peer.AllowedIPs[0] != "10.77.0.0/24" {
		t.Errorf("allowed ips = %v, want only the Alcea network", peer.AllowedIPs)
	}
	if peer.PresharedKey == "" || peer.PresharedKey != result.WireGuard.PresharedKey {
		t.Error("the preshared key from the coordinator must be used")
	}
	if config.Interface.MTU != 1420 {
		t.Errorf("mtu = %d", config.Interface.MTU)
	}

	ourPublic, err := config.PublicKey()
	if err != nil {
		t.Fatalf("PublicKey: %v", err)
	}
	device, err := registry.DeviceByID(result.Device.ID)
	if err != nil {
		t.Fatalf("DeviceByID: %v", err)
	}
	if device.PublicKey != ourPublic {
		t.Errorf("the coordinator must store our generated key, got %q want %q", device.PublicKey, ourPublic)
	}
	if device.PresharedKey == "" {
		t.Error("the coordinator must store the preshared key it handed out")
	}

	peers, err := registry.DevicePeers()
	if err != nil {
		t.Fatalf("DevicePeers: %v", err)
	}
	if len(peers) != 1 || peers[0].PresharedKey != device.PresharedKey {
		t.Errorf("the peer sync must use the same preshared key: %+v", peers)
	}

	reparsed, err := wgconf.Parse(config.Marshal())
	if err != nil {
		t.Fatalf("the generated config must be readable back: %v", err)
	}
	if reparsed.PrimaryAddress() != result.Device.MeshIP {
		t.Errorf("address after a round trip = %q", reparsed.PrimaryAddress())
	}
}

func TestJoinKeepsOurKeysWhenThereIsNoNetworkSettings(t *testing.T) {
	registry := newTestRegistry(t)
	_, code, err := registry.CreateInvite("", "", 1, time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}

	server := httptest.NewServer((&api.Server{Registry: registry, Version: "test"}).Handler())
	defer server.Close()

	client, err := coordclient.NewClient(coordclient.Options{
		Endpoints: []coordclient.Endpoint{{Name: "test", BaseURL: server.URL}},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	key, err := identity.Generate()
	if err != nil {
		t.Fatalf("identity.Generate: %v", err)
	}

	_, config, generated, err := joinWithInvite(client, &settings.Settings{}, key, code)
	if err != nil {
		t.Fatalf("joinWithInvite: %v", err)
	}
	if !generated {
		t.Error("keys must still be generated")
	}
	if _, err := config.PublicKey(); err != nil {
		t.Errorf("the generated key must be usable: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(config.Interface.PrivateKey), "") {
		t.Error("the private key must stay in the config")
	}
	encoded, err := base64.StdEncoding.DecodeString(config.Interface.PrivateKey)
	if err != nil || len(encoded) != 32 {
		t.Errorf("the generated private key must be 32 bytes of base64: err=%v len=%d", err, len(encoded))
	}
}
func TestJoinCanHandOutAFullTunnel(t *testing.T) {
	registry := newTestRegistry(t)
	_, code, err := registry.CreateInvite("", "", 1, time.Hour)
	if err != nil {
		t.Fatalf("CreateInvite: %v", err)
	}

	serverPrivate, err := wgconf.GeneratePrivateKey()
	if err != nil {
		t.Fatalf("GeneratePrivateKey: %v", err)
	}
	serverPublic, err := wgconf.PublicKeyFrom(serverPrivate)
	if err != nil {
		t.Fatalf("PublicKeyFrom: %v", err)
	}

	server := httptest.NewServer((&api.Server{
		Registry:                 registry,
		Version:                  "test",
		Pool:                     "10.77.0.0/24",
		WireGuardServerPublicKey: serverPublic,
		WireGuardEndpoint:        "vps.example:52829",
		WireGuardMTU:             1420,
		WireGuardAllowedIPs:      []string{"0.0.0.0/0", "::/0"},
		WireGuardDNS:             []string{"10.77.0.1"},
	}).Handler())
	defer server.Close()

	client, err := coordclient.NewClient(coordclient.Options{
		Endpoints: []coordclient.Endpoint{{Name: "test", BaseURL: server.URL}},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	key, err := identity.Generate()
	if err != nil {
		t.Fatalf("identity.Generate: %v", err)
	}

	result, config, generated, err := joinWithInvite(client, &settings.Settings{}, key, code)
	if err != nil {
		t.Fatalf("joinWithInvite: %v", err)
	}
	if !generated || result.WireGuard == nil {
		t.Fatal("the coordinator must hand out the network settings")
	}
	if err := applyWireGuard(config, result.WireGuard); err != nil {
		t.Fatalf("applyWireGuard: %v", err)
	}

	if len(config.Peers) != 1 {
		t.Fatalf("peers = %d", len(config.Peers))
	}
	if got := config.Peers[0].AllowedIPs; len(got) != 2 || got[0] != "0.0.0.0/0" {
		t.Errorf("allowed ips = %v, want a full tunnel", got)
	}
	if len(config.Interface.DNS) != 1 || config.Interface.DNS[0] != "10.77.0.1" {
		t.Errorf("dns = %v, want the resolver from the coordinator", config.Interface.DNS)
	}

	reparsed, err := wgconf.Parse(config.Marshal())
	if err != nil {
		t.Fatalf("the generated config must be readable back: %v", err)
	}
	if len(reparsed.Interface.DNS) != 1 {
		t.Errorf("dns after a round trip = %v", reparsed.Interface.DNS)
	}
	if got := reparsed.Peers[0].AllowedIPs; len(got) != 2 {
		t.Errorf("allowed ips after a round trip = %v", got)
	}
}
