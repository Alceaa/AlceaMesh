package main

import (
	"testing"
	"time"

	"alceacore.ru/alceamesh/internal/update"
)

func TestUpdateStartupDecision(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name    string
		current string
		marker  update.Marker
		want    startupAction
	}{
		{
			name:    "the new version started after the update",
			current: "1.1.1",
			marker:  update.Marker{Version: "1.1.1", StartedAt: now.Add(-30 * time.Second)},
			want:    startAfterUpdate,
		},
		{
			name:    "the old version was started while the installer works",
			current: "1.1.0",
			marker:  update.Marker{Version: "1.1.1", StartedAt: now.Add(-30 * time.Second)},
			want:    blockForUpdate,
		},
		{
			name:    "the marker is too old to block anything",
			current: "1.1.0",
			marker:  update.Marker{Version: "1.1.1", StartedAt: now.Add(-20 * time.Minute)},
			want:    startNormally,
		},
		{
			name:    "a marker without a time is ignored",
			current: "1.1.0",
			marker:  update.Marker{Version: "1.1.1"},
			want:    startNormally,
		},
		{
			name:    "the same version with extra spaces counts as updated",
			current: " 1.1.1 ",
			marker:  update.Marker{Version: "1.1.1", StartedAt: now},
			want:    startAfterUpdate,
		},
		{
			name:    "an empty marker version never matches",
			current: "1.1.1",
			marker:  update.Marker{Version: "  ", StartedAt: now},
			want:    blockForUpdate,
		},
	}

	for _, test := range cases {
		if got := updateStartupDecision(test.current, test.marker); got != test.want {
			t.Errorf("%s: decision = %d, want %d", test.name, got, test.want)
		}
	}
}
