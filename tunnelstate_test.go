package main

import (
	"testing"

	"alceacore.ru/alceamesh/internal/ipc"
)

func TestCarriesAddress(t *testing.T) {
	addresses := []string{"10.66.66.15/32", "fd42:42:42::15/128"}
	if !carriesAddress(addresses, "10.66.66.15") {
		t.Error("the mesh address must be recognised next to its mask")
	}
	if !carriesAddress(addresses, "fd42:42:42::15") {
		t.Error("the IPv6 address must be recognised too")
	}
	if carriesAddress(addresses, "10.66.66.2") {
		t.Error("another address must not match")
	}
	if carriesAddress(nil, "10.66.66.15") {
		t.Error("an empty list must not match")
	}
}

func TestRunningTunnelMatchesByAddress(t *testing.T) {
	tunnels := []ipc.TunnelInfo{
		{Name: "AlceaMesh", Running: false, Addresses: []string{"10.66.66.15/32"}},
		{Name: "wg0-client-Dukipo2", Running: true, Addresses: []string{"10.66.66.15/32"}},
	}

	tunnel, ok := runningTunnel(tunnels, "другое-имя", "10.66.66.15")
	if !ok {
		t.Fatal("a running tunnel with our address must be found even when its name differs")
	}
	if tunnel.Name != "wg0-client-Dukipo2" {
		t.Errorf("name = %q, want the tunnel that is actually running", tunnel.Name)
	}

	if _, ok := runningTunnel(tunnels, "нет такого", "10.9.9.9"); ok {
		t.Error("a tunnel with another address must not match")
	}
	if _, ok := runningTunnel(tunnels, "AlceaMesh", ""); ok {
		t.Error("a stopped tunnel must not be reported as running")
	}
}
