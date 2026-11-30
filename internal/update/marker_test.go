package update

import (
	"os"
	"testing"
	"time"
)

func TestMarkerRoundTrip(t *testing.T) {
	dir := t.TempDir()

	if _, ok := ReadMarker(dir); ok {
		t.Fatal("an empty folder must have no marker")
	}
	if err := WriteMarker(dir, "1.1.0"); err != nil {
		t.Fatalf("WriteMarker: %v", err)
	}

	marker, ok := ReadMarker(dir)
	if !ok {
		t.Fatal("the marker must be readable")
	}
	if marker.Version != "1.1.0" {
		t.Errorf("version = %q, want 1.1.0", marker.Version)
	}
	if !marker.Fresh(InstallWindow) {
		t.Error("a fresh marker must be inside the install window")
	}
	if marker.Stale() {
		t.Error("a fresh marker must not be stale")
	}

	if err := ClearMarker(dir); err != nil {
		t.Fatalf("ClearMarker: %v", err)
	}
	if _, ok := ReadMarker(dir); ok {
		t.Error("the marker must be gone")
	}
	if err := ClearMarker(dir); err != nil {
		t.Errorf("clearing a missing marker must not fail: %v", err)
	}
}

func TestMarkerRejectsBrokenFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(MarkerPath(dir), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, ok := ReadMarker(dir); ok {
		t.Error("a broken marker must be ignored")
	}

	if err := os.WriteFile(MarkerPath(dir), []byte(`{"version":"  "}`), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, ok := ReadMarker(dir); ok {
		t.Error("a marker without a version must be ignored")
	}
}

func TestMarkerWindows(t *testing.T) {
	marker := Marker{Version: "1.1.0", StartedAt: time.Now().Add(-time.Minute)}
	if !marker.Fresh(InstallWindow) {
		t.Error("a one minute old marker must be inside the install window")
	}
	if !marker.Fresh(MarkerTTL) {
		t.Error("a one minute old marker must be fresh")
	}

	old := Marker{Version: "1.1.0", StartedAt: time.Now().Add(-20 * time.Minute)}
	if old.Fresh(InstallWindow) {
		t.Error("a 20 minute old marker must not block the app")
	}
	if old.Stale() {
		t.Error("a 20 minute old marker is still inside the marker ttl")
	}

	expired := Marker{Version: "1.1.0", StartedAt: time.Now().Add(-2 * time.Hour)}
	if !expired.Stale() {
		t.Error("a two hour old marker must be stale")
	}

	zero := Marker{Version: "1.1.0"}
	if zero.Fresh(InstallWindow) {
		t.Error("a marker without a time must not be trusted")
	}
}

func TestMarkerNeedsAFolder(t *testing.T) {
	if err := WriteMarker("  ", "1.1.0"); err == nil {
		t.Error("an empty folder must be rejected")
	}
	if err := ClearMarker(""); err != nil {
		t.Errorf("clearing without a folder must be quiet, got %v", err)
	}
}
