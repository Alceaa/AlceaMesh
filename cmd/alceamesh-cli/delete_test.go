package main

import (
	"strings"
	"testing"

	"alceacore.ru/alceamesh/internal/coordinator"
)

func devices() []coordinator.DeviceView {
	return []coordinator.DeviceView{
		{ID: "aaaaaaaaaaaaaaaa", Name: "Dukipo", MeshIP: "10.66.66.3"},
		{ID: "bbbbbbbbbbbbbbbb", Name: "Dukipo", MeshIP: "10.66.66.15"},
		{ID: "cccccccccccccccc", Name: "Alcea", MeshIP: "10.66.66.2"},
	}
}

func TestPickDeviceByMeshIP(t *testing.T) {
	id, err := pickDevice(devices(), "", "10.66.66.15")
	if err != nil {
		t.Fatalf("pickDevice: %v", err)
	}
	if id != "bbbbbbbbbbbbbbbb" {
		t.Errorf("id = %q, want the device with that address", id)
	}
}

func TestPickDeviceByNameIsCaseInsensitive(t *testing.T) {
	all := devices()[:1]
	id, err := pickDevice(all, "dukipo", "")
	if err != nil {
		t.Fatalf("pickDevice: %v", err)
	}
	if id != "aaaaaaaaaaaaaaaa" {
		t.Errorf("id = %q", id)
	}
}

func TestPickDeviceRefusesAnAmbiguousName(t *testing.T) {
	_, err := pickDevice(devices(), "Dukipo", "")
	if err == nil {
		t.Fatal("two devices with the same name must not be deleted silently")
	}
	if !strings.Contains(err.Error(), "several devices") || !strings.Contains(err.Error(), "bbbbbbbbbbbbbbbb") {
		t.Errorf("err = %v, want a hint with the matching ids", err)
	}
}

func TestPickDeviceReportsNoMatch(t *testing.T) {
	if _, err := pickDevice(devices(), "нет такого", ""); err == nil {
		t.Error("an unknown name must fail")
	}
	if _, err := pickDevice(devices(), "", "10.9.9.9"); err == nil {
		t.Error("an unknown address must fail")
	}
}

func TestAdminKeyHintExplainsHowToGetIt(t *testing.T) {
	if !strings.Contains(adminKeyHint, "ALCEAMESH_ADMIN_KEY") || !strings.Contains(adminKeyHint, "alceacoord.env") {
		t.Errorf("the hint must tell where to take the key, got %q", adminKeyHint)
	}
}
