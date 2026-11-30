package main

import (
	"crypto/tls"
	"testing"

	"alceacore.ru/alceamesh/internal/trust"
)

func TestCoordinatorOptionsUseThePinnedRootForHTTPS(t *testing.T) {
	options, err := coordinatorOptions("https://10.66.66.1:7443", "admin")
	if err != nil {
		t.Fatalf("coordinatorOptions: %v", err)
	}
	if options.TLS == nil {
		t.Fatal("an https coordinator must be verified against our own root, not the system one")
	}
	if options.TLS.RootCAs == nil || len(options.TLS.RootCAs.Subjects()) == 0 {
		t.Error("the pinned root must be in the pool")
	}
	if options.TLS.MinVersion != tls.VersionTLS13 {
		t.Errorf("MinVersion = %x, want TLS 1.3", options.TLS.MinVersion)
	}
	if options.TLS.InsecureSkipVerify {
		t.Error("certificate checks must stay on")
	}
	if options.TLS.ServerName != trust.ServerName {
		t.Errorf("ServerName = %q, want %q", options.TLS.ServerName, trust.ServerName)
	}
	if len(options.Endpoints) != 1 || options.Endpoints[0].BaseURL != "https://10.66.66.1:7443" {
		t.Errorf("endpoints = %+v", options.Endpoints)
	}
	if options.Auth != "admin" {
		t.Errorf("auth = %q", options.Auth)
	}
}

func TestCoordinatorOptionsKeepPlainHTTP(t *testing.T) {
	options, err := coordinatorOptions("http://127.0.0.1:7799", "")
	if err != nil {
		t.Fatalf("coordinatorOptions: %v", err)
	}
	if options.TLS != nil {
		t.Error("a plain http coordinator needs no TLS configuration")
	}
	if options.Endpoints[0].BaseURL != "http://127.0.0.1:7799" {
		t.Errorf("endpoints = %+v", options.Endpoints)
	}
}
