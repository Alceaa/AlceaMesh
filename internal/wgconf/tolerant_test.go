package wgconf

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"
)

const tolerantConfig = `[Interface]
PrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=
Address = 10.66.66.5/27

[Peer]
PublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=
AllowedIPs = 10.66.66.0/24
Endpoint = 89.19.217.209:52828
PersistentKeepalive = 25
`

func encodeUTF16(text string, order binary.ByteOrder) []byte {
	units := utf16.Encode([]rune(text))
	out := []byte{}
	for _, unit := range units {
		pair := make([]byte, 2)
		order.PutUint16(pair, unit)
		out = append(out, pair...)
	}
	return out
}

func TestParseAcceptsSplitTunnelConfig(t *testing.T) {
	config, err := Parse([]byte(tolerantConfig))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if config.PrimaryAddress() != "10.66.66.5" {
		t.Errorf("address = %q", config.PrimaryAddress())
	}
	if len(config.Peers) != 1 || strings.Join(config.Peers[0].AllowedIPs, ",") != "10.66.66.0/24" {
		t.Errorf("allowed ips = %+v", config.Peers)
	}
}

func TestParseAcceptsBOMAndEncoding(t *testing.T) {
	cases := map[string][]byte{
		"utf8 bom":     append([]byte{0xEF, 0xBB, 0xBF}, []byte(tolerantConfig)...),
		"utf16 le bom": append([]byte{0xFF, 0xFE}, encodeUTF16(tolerantConfig, binary.LittleEndian)...),
		"utf16 be bom": append([]byte{0xFE, 0xFF}, encodeUTF16(tolerantConfig, binary.BigEndian)...),
		"crlf":         []byte(strings.ReplaceAll(tolerantConfig, "\n", "\r\n")),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			config, err := Parse(data)
			if err != nil {
				t.Fatalf("a config saved by Windows tools must be readable: %v", err)
			}
			if config.PrimaryAddress() != "10.66.66.5" {
				t.Errorf("address = %q", config.PrimaryAddress())
			}
		})
	}
}

func TestParseAddsTheDefaultMask(t *testing.T) {
	config, err := Parse([]byte(`[Interface]
PrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=
Address = 10.66.66.5, fd00::5

[Peer]
PublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=
AllowedIPs = 10.66.66.0/24
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := strings.Join(config.Interface.Address, ",")
	if got != "10.66.66.5/32,fd00::5/128" {
		t.Errorf("addresses = %q, want the default masks to be added", got)
	}
	if config.PrimaryAddress() != "10.66.66.5" {
		t.Errorf("PrimaryAddress = %q", config.PrimaryAddress())
	}
}

func TestExplainTurnsErrorsIntoAdvice(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{
			name: "line without a pair",
			data: "[Interface]\nPrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=\nне пара\n",
			want: "UTF-8",
		},
		{
			name: "no private key",
			data: "[Interface]\nAddress = 10.0.0.2/24\n",
			want: "закрытого ключа",
		},
		{
			name: "no public key",
			data: "[Interface]\nPrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=\n[Peer]\nAllowedIPs = 10.0.0.0/24\n",
			want: "публичного ключа сервера",
		},
		{
			name: "allowed ips without mask",
			data: "[Interface]\nPrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=\n[Peer]\nPublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=\nAllowedIPs = 10.0.0.0\n",
			want: "AllowedIPs",
		},
		{
			name: "garbage",
			data: "[Interface]\nPrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=\nЧто-то = да\n",
			want: "неизвестный параметр",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := Parse([]byte(test.data))
			if err == nil {
				t.Fatalf("expected an error")
			}
			text := Explain(err)
			if !strings.Contains(strings.ToLower(text), strings.ToLower(test.want)) {
				t.Errorf("Explain = %q, want a hint about %q", text, test.want)
			}
			if !hasCyrillic(text) {
				t.Errorf("Explain must speak Russian, got %q", text)
			}
		})
	}

	if Explain(nil) != "" {
		t.Error("Explain of nothing must be empty")
	}
	if Explain(errors.New("something unexpected")) != "Файл конфигурации не подходит. Проверьте, что это .conf из WireGuard." {
		t.Errorf("an unfamiliar error must fall back, got %q", Explain(errors.New("something unexpected")))
	}
}

func hasCyrillic(value string) bool {
	for _, symbol := range value {
		if symbol >= 'А' && symbol <= 'я' {
			return true
		}
	}
	return false
}
