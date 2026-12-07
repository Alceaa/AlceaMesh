package audit

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type Entry struct {
	At         time.Time `json:"at"`
	Event      string    `json:"event"`
	DeviceID   string    `json:"deviceID,omitempty"`
	DeviceName string    `json:"deviceName,omitempty"`
	InviteID   string    `json:"inviteID,omitempty"`
	Remote     string    `json:"remote,omitempty"`
	Result     string    `json:"result"`
	Reason     string    `json:"reason,omitempty"`
	Detail     string    `json:"detail,omitempty"`
}

const defaultHistory = 500

type Logger struct {
	mu      sync.Mutex
	out     io.Writer
	now     func() time.Time
	history []Entry
	limit   int
}

func New(out io.Writer) *Logger {
	return &Logger{out: out, now: time.Now, limit: defaultHistory}
}

func (l *Logger) SetHistoryLimit(limit int) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if limit < 0 {
		limit = 0
	}
	l.limit = limit
	if len(l.history) > l.limit {
		l.history = append([]Entry(nil), l.history[len(l.history)-l.limit:]...)
	}
}

func (l *Logger) Recent(count int) []Entry {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if count <= 0 || count > len(l.history) {
		count = len(l.history)
	}
	result := make([]Entry, 0, count)
	for index := len(l.history) - 1; index >= 0 && len(result) < count; index-- {
		result = append(result, l.history[index])
	}
	return result
}

func NewFile(path string) (*Logger, io.Closer, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, nil, fmt.Errorf("audit: cannot create the folder %s: %w", dir, err)
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("audit: open %s: %w", path, err)
	}
	return New(file), file, nil
}

func NewStdLogger() *Logger {
	return New(&standardWriter{})
}

func (l *Logger) Log(entry Entry) {
	if l == nil || l.out == nil {
		return
	}
	if entry.At.IsZero() {
		entry.At = l.now()
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.out.Write(append(data, '\n'))
	if l.limit > 0 {
		l.history = append(l.history, entry)
		if len(l.history) > l.limit {
			l.history = append([]Entry(nil), l.history[len(l.history)-l.limit:]...)
		}
	}
}

type standardWriter struct{}

func (w *standardWriter) Write(data []byte) (int, error) {
	log.Print("audit " + string(data[:len(data)-1]))
	return len(data), nil
}
