package main

import (
	"strings"
	"testing"

	"alceacore.ru/alceamesh/internal/ipc"
)

func TestDescribeHandshake(t *testing.T) {
	cases := []struct {
		age  int64
		want string
	}{
		{-1, "сервер не подтверждает"},
		{0, "just now"},
		{1, "1 second ago"},
		{45, "45 seconds ago"},
		{90, "1 minutes ago"},
		{7200, "2 hours ago"},
	}
	for _, test := range cases {
		got := describeHandshake(ipc.PeerInfo{HandshakeAge: test.age})
		if !strings.Contains(got, test.want) {
			t.Errorf("age %d: describeHandshake = %q, want %q", test.age, got, test.want)
		}
	}
}

func TestHumanBytes(t *testing.T) {
	cases := []struct {
		value int64
		want  string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{2048, "2.0 KiB"},
		{3 * 1024 * 1024, "3.0 MiB"},
		{5 * 1024 * 1024 * 1024, "5.0 GiB"},
	}
	for _, test := range cases {
		if got := humanBytes(test.value); got != test.want {
			t.Errorf("humanBytes(%d) = %q, want %q", test.value, got, test.want)
		}
	}
}
