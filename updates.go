package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"alceacore.ru/alceamesh/internal/datadir"
	"alceacore.ru/alceamesh/internal/settings"
	"alceacore.ru/alceamesh/internal/update"
	"alceacore.ru/alceamesh/internal/version"
)

const defaultUpdateManifest = "https://alceacore.ru/alceamesh/latest.json"

type UpdateState struct {
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	Notes      string `json:"notes"`
	Available  bool   `json:"available"`
	Auto       bool   `json:"auto"`
	Message    string `json:"message"`
	Phase      string `json:"phase"`
	Received   int64  `json:"received"`
	Total      int64  `json:"total"`
	Installing bool   `json:"installing"`
	Error      string `json:"error"`
	Updated    string `json:"updated"`
}

type installStatus struct {
	mu        sync.Mutex
	phase     string
	version   string
	received  int64
	total     int64
	failure   string
	running   bool
	notice    string
	aborted   bool
	committed bool
}

var install installStatus

func updateManifestURL() string {
	if value := strings.TrimSpace(os.Getenv("ALCEAMESH_UPDATE_MANIFEST")); value != "" {
		return value
	}
	if stored, err := settings.Load(); err == nil {
		if value := strings.TrimSpace(stored.UpdateManifest); value != "" {
			return value
		}
	}
	return defaultUpdateManifest
}

func autoUpdateEnabled() bool {
	stored, err := settings.Load()
	if err != nil || stored.AutoUpdate == nil {
		return false
	}
	return *stored.AutoUpdate
}

func updateDir() string {
	return filepath.Join(datadir.Dir(), "updates")
}

func appDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Dir(exe)
}

func (s *installStatus) begin(version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = string(update.PhaseDownload)
	s.version = version
	s.received = 0
	s.total = 0
	s.failure = ""
	s.running = true
}

func (s *installStatus) progress(report update.Progress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = string(report.Phase)
	if report.Received > s.received {
		s.received = report.Received
	}
	if report.Total > 0 {
		s.total = report.Total
	}
}

func (s *installStatus) phaseOnly(phase string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = phase
}

func (s *installStatus) fail(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.phase = ""
	s.failure = message
	s.running = false
}

func (s *installStatus) setNotice(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notice = message
}

func (s *installStatus) busy() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *installStatus) abort() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aborted = true
	s.running = false
}

func (s *installStatus) isAborted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.aborted
}

func (s *installStatus) commit() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.committed = true
}

func (s *installStatus) committedToUpdate() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.committed
}

func (s *installStatus) apply(state *UpdateState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state.Phase = s.phase
	if s.version != "" {
		state.Latest = s.version
	}
	state.Received = s.received
	state.Total = s.total
	state.Installing = s.running
	state.Error = s.failure
	if s.notice != "" {
		state.Updated = s.notice
		s.notice = ""
	}
}

type startupAction int

const (
	startNormally startupAction = iota
	startAfterUpdate
	blockForUpdate
)

func updateStartupDecision(current string, marker update.Marker) startupAction {
	if strings.EqualFold(strings.TrimSpace(marker.Version), strings.TrimSpace(current)) {
		return startAfterUpdate
	}
	if marker.Fresh(update.InstallWindow) {
		return blockForUpdate
	}
	return startNormally
}

func updateStartupGate() {
	dir := datadir.Dir()
	marker, ok := update.ReadMarker(dir)
	if !ok {
		return
	}
	switch updateStartupDecision(version.String(), marker) {
	case startAfterUpdate:
		_ = update.ClearMarker(dir)
		install.setNotice("Обновление установлено: версия " + version.String() + ".")
	case blockForUpdate:
		showUpdateInProgress(marker.Version)
		os.Exit(0)
	default:
		_ = update.ClearMarker(dir)
	}
}

func (m *MetaService) UpdateCheck() UpdateState {
	state := UpdateState{Current: version.String(), Auto: autoUpdateEnabled()}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	release, err := update.Fetch(ctx, &http.Client{Timeout: 25 * time.Second}, updateManifestURL())
	if err != nil {
		state.Message = friendlyText(err, fallbackNetwork)
		install.apply(&state)
		return state
	}

	cleanupDownloads(release.Version)
	state.Latest = release.Version
	state.Notes = release.Notes
	state.Available = update.IsNewer(version.String(), release.Version)
	if !state.Available {
		state.Message = "Установлена последняя версия."
	}
	install.apply(&state)
	return state
}

func (m *MetaService) UpdateStatus() UpdateState {
	state := UpdateState{Current: version.String(), Auto: autoUpdateEnabled()}
	install.apply(&state)
	return state
}

func (m *MetaService) InstallUpdate() (string, error) {
	if install.busy() {
		return "", errors.New("Обновление уже скачивается.")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	release, err := update.Fetch(ctx, &http.Client{Timeout: 30 * time.Second}, updateManifestURL())
	cancel()
	if err != nil {
		return "", friendlyError(err, fallbackNetwork)
	}
	if !update.IsNewer(version.String(), release.Version) {
		return "Обновление не требуется.", nil
	}

	install.begin(release.Version)
	go downloadAndInstall(release)
	return "Скачиваю обновление до версии " + release.Version + ".", nil
}

func downloadAndInstall(release update.Release) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	client := &http.Client{Timeout: 20 * time.Minute}
	installer, err := update.Download(ctx, client, release, updateDir(), install.progress)
	if err != nil {
		_ = update.ClearMarker(datadir.Dir())
		install.fail(friendlyError(err, fallbackTransfer).Error())
		return
	}
	if install.isAborted() {
		return
	}

	install.commit()
	if err := update.WriteMarker(datadir.Dir(), release.Version); err != nil {
		install.fail(friendlyError(err, fallbackSettings).Error())
		return
	}
	install.phaseOnly(string(update.PhaseLaunch))
	if err := launchInstaller(installer); err != nil {
		_ = update.ClearMarker(datadir.Dir())
		install.fail(friendlyError(err, fallbackService).Error())
		return
	}
	quitSoon()
}

func updateShutdownCleanup() {
	if install.committedToUpdate() {
		return
	}
	install.abort()
	_ = update.ClearMarker(datadir.Dir())
}

func (m *MetaService) AutoUpdate() bool {
	return autoUpdateEnabled()
}

func (m *MetaService) SetAutoUpdate(enabled bool) error {
	stored, err := settings.Load()
	if err != nil {
		return friendlyError(err, fallbackSettings)
	}
	stored.AutoUpdate = &enabled
	return friendlyError(stored.Save(), fallbackSettings)
}

func (m *MetaService) UpdateSource() string {
	return updateManifestURL()
}

func launchInstaller(path string) error {
	args := []string{"--quiet", "--restart-app"}
	if dir := appDir(); dir != "" {
		args = append(args, "--dir", dir)
	}
	command := exec.Command(path, args...)
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

func quitSoon() {
	go func() {
		time.Sleep(1500 * time.Millisecond)
		if appInstance != nil {
			appInstance.Quit()
		}
	}()
}

func cleanupDownloads(keep string) {
	dir := updateDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	keepName := "AlceaMesh-Setup-" + keep + ".exe"
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		stale := strings.HasSuffix(lower, ".part") ||
			(strings.HasPrefix(name, "AlceaMesh-Setup-") && strings.HasSuffix(lower, ".exe") && !strings.EqualFold(name, keepName))
		if !stale {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}
