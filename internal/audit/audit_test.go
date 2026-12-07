package audit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLogWritesOneJSONLinePerEntry(t *testing.T) {
	var buffer bytes.Buffer
	logger := New(&buffer)

	logger.Log(Entry{Event: "enroll", Result: "ok", DeviceID: "d1", DeviceName: "ноут", Remote: "10.0.0.9:5555"})
	logger.Log(Entry{Event: "enroll", Result: "fail", Reason: "unknown_invite", Remote: "10.0.0.9:5556"})

	lines := strings.Split(strings.TrimSpace(buffer.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2: %q", len(lines), buffer.String())
	}

	var first Entry
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if first.Event != "enroll" || first.Result != "ok" || first.DeviceID != "d1" {
		t.Errorf("entry = %+v", first)
	}
	if first.At.IsZero() {
		t.Error("the entry must carry a timestamp")
	}

	var second Entry
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if second.Reason != "unknown_invite" {
		t.Errorf("reason = %q", second.Reason)
	}
}

func TestFileLoggerAppendsAndProtectsTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")

	logger, closer, err := NewFile(path)
	if err != nil {
		t.Fatalf("NewFile: %v", err)
	}
	logger.Log(Entry{Event: "invite", Result: "created", InviteID: "i1"})
	if err := closer.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	second, closer2, err := NewFile(path)
	if err != nil {
		t.Fatalf("NewFile (second): %v", err)
	}
	second.Log(Entry{Event: "device", Result: "revoked", DeviceID: "d9"})
	if err := closer2.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2 (the file must be appended to)", len(lines))
	}
	if !strings.Contains(lines[1], "revoked") {
		t.Errorf("second line = %q", lines[1])
	}
}

func TestFileLoggerReportsBadPath(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, _, err := NewFile(filepath.Join(blocker, "audit.log")); err == nil {
		t.Error("a file in place of the folder must be reported")
	}
}

func TestFileLoggerCreatesTheFolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "nested", "audit.log")
	logger, closer, err := NewFile(path)
	if err != nil {
		t.Fatalf("NewFile must create the folder: %v", err)
	}
	defer closer.Close()
	logger.Log(Entry{Event: "test"})

	if _, err := os.Stat(path); err != nil {
		t.Errorf("the log must exist: %v", err)
	}
}

func TestLoggerKeepsRecentEntries(t *testing.T) {
	logger := New(&strings.Builder{})

	logger.Log(Entry{Event: "first", Result: "ok"})
	logger.Log(Entry{Event: "second", Result: "deny", Reason: "bad_signature"})
	logger.Log(Entry{Event: "third", Result: "ok"})

	recent := logger.Recent(2)
	if len(recent) != 2 {
		t.Fatalf("entries = %d, want 2", len(recent))
	}
	if recent[0].Event != "third" || recent[1].Event != "second" {
		t.Errorf("the newest entry must come first, got %+v", recent)
	}
	if all := logger.Recent(0); len(all) != 3 {
		t.Errorf("Recent(0) = %d entries, want all 3", len(all))
	}
	if none := logger.Recent(99); len(none) != 3 {
		t.Errorf("asking for more than we have must return everything, got %d", len(none))
	}
}

func TestLoggerHistoryLimit(t *testing.T) {
	logger := New(&strings.Builder{})
	logger.SetHistoryLimit(2)

	for _, event := range []string{"one", "two", "three", "four"} {
		logger.Log(Entry{Event: event, Result: "ok"})
	}

	recent := logger.Recent(10)
	if len(recent) != 2 {
		t.Fatalf("entries = %d, want the limit of 2", len(recent))
	}
	if recent[0].Event != "four" || recent[1].Event != "three" {
		t.Errorf("history = %+v, want the last two events", recent)
	}

	logger.SetHistoryLimit(0)
	if entries := logger.Recent(10); len(entries) != 0 {
		t.Errorf("a zero limit must keep nothing, got %d entries", len(entries))
	}
	logger.Log(Entry{Event: "five", Result: "ok"})
	if entries := logger.Recent(10); len(entries) != 0 {
		t.Errorf("with history off nothing must be kept, got %d entries", len(entries))
	}
}

func TestNilLoggerIsQuietForHistory(t *testing.T) {
	var logger *Logger
	logger.Log(Entry{Event: "test", Result: "ok"})
	if entries := logger.Recent(5); entries != nil {
		t.Errorf("a nil logger must report nothing, got %+v", entries)
	}
	logger.SetHistoryLimit(10)
}

func TestNilLoggerIsSafe(t *testing.T) {
	var logger *Logger
	logger.Log(Entry{Event: "enroll"})
}

func TestNowOverride(t *testing.T) {
	var buffer bytes.Buffer
	logger := New(&buffer)
	fixed := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	logger.now = func() time.Time { return fixed }
	logger.Log(Entry{Event: "test"})

	var entry Entry
	if err := json.Unmarshal([]byte(strings.TrimSpace(buffer.String())), &entry); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !entry.At.Equal(fixed) {
		t.Errorf("at = %s, want %s", entry.At, fixed)
	}
}
