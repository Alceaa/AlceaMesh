package update

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	MarkerName    = "update.inprogress"
	MarkerTTL     = 30 * time.Minute
	InstallWindow = 10 * time.Minute
)

type Marker struct {
	Version   string    `json:"version"`
	StartedAt time.Time `json:"started_at"`
}

func MarkerPath(dir string) string {
	return filepath.Join(dir, MarkerName)
}

func WriteMarker(dir, version string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("update: data directory is required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	payload, err := json.Marshal(Marker{
		Version:   strings.TrimSpace(version),
		StartedAt: time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	return os.WriteFile(MarkerPath(dir), payload, 0o644)
}

func ReadMarker(dir string) (Marker, bool) {
	payload, err := os.ReadFile(MarkerPath(dir))
	if err != nil {
		return Marker{}, false
	}
	var marker Marker
	if err := json.Unmarshal(payload, &marker); err != nil {
		return Marker{}, false
	}
	if strings.TrimSpace(marker.Version) == "" {
		return Marker{}, false
	}
	return marker, true
}

func ClearMarker(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	err := os.Remove(MarkerPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (m Marker) Age() time.Duration {
	return time.Since(m.StartedAt)
}

func (m Marker) Fresh(window time.Duration) bool {
	if m.StartedAt.IsZero() || window <= 0 {
		return false
	}
	age := m.Age()
	if age < -time.Minute {
		return false
	}
	return age <= window
}

func (m Marker) Stale() bool {
	return !m.Fresh(MarkerTTL)
}
