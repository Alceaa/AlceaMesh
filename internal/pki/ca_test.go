package pki

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/x509"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

const testPassphrase = "короткий-тестовый-пароль"

func rawKeyBytes(t *testing.T, signer crypto.Signer) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(signer)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	return der
}

func TestCreateRootKeyAlgorithms(t *testing.T) {
	ecdsaRoot, _, ecdsaKey, err := CreateRootWithAlgorithm("Root", 10, "")
	if err != nil {
		t.Fatalf("CreateRootWithAlgorithm: %v", err)
	}
	if _, ok := ecdsaRoot.Cert.PublicKey.(*ecdsa.PublicKey); !ok {
		t.Errorf("the default root key must be ecdsa (Firefox drops ed25519 chains), got %T", ecdsaRoot.Cert.PublicKey)
	}
	if _, ok := ecdsaKey.(*ecdsa.PrivateKey); !ok {
		t.Errorf("the default root signer must be ecdsa, got %T", ecdsaKey)
	}

	legacyRoot, _, legacyKey, err := CreateRootWithAlgorithm("Root", 10, KeyAlgorithmEd25519)
	if err != nil {
		t.Fatalf("CreateRootWithAlgorithm(ed25519): %v", err)
	}
	if _, ok := legacyRoot.Cert.PublicKey.(ed25519.PublicKey); !ok {
		t.Errorf("ed25519 must stay available on request, got %T", legacyRoot.Cert.PublicKey)
	}

	if _, _, _, err := CreateRootWithAlgorithm("Root", 10, "rsa-4096"); err == nil {
		t.Error("an unknown key algorithm must be refused")
	}
	if legacyKey == nil {
		t.Error("the legacy signer must be returned for callers that need it")
	}
}

func TestChainWithoutEd25519WorksForEveryClient(t *testing.T) {
	root, rootPEM, rootKey, err := CreateRootWithAlgorithm("AlceaMesh ECDSA Root", 10, KeyAlgorithmECDSA)
	if err != nil {
		t.Fatalf("CreateRoot: %v", err)
	}

	keyPEM, err := EncodePrivateKey(rootKey, testPassphrase)
	if err != nil {
		t.Fatalf("EncodePrivateKey: %v", err)
	}
	loaded, err := LoadRoot(rootPEM, keyPEM, testPassphrase)
	if err != nil {
		t.Fatalf("an ecdsa root must be loadable from disk: %v", err)
	}

	issued, err := loaded.IssueServer(ServerOptions{
		DNSNames: []string{"mesh.alceacore.ru"},
		IPs:      []net.IP{net.ParseIP("10.66.66.1")},
	})
	if err != nil {
		t.Fatalf("IssueServer: %v", err)
	}

	if !strings.HasPrefix(issued.Certificate.SignatureAlgorithm.String(), "ECDSA") {
		t.Errorf("the leaf must be signed with an ecdsa key, got %s", issued.Certificate.SignatureAlgorithm)
	}
	if _, ok := issued.Certificate.PublicKey.(*ecdsa.PublicKey); !ok {
		t.Errorf("the leaf key must be ecdsa, got %T", issued.Certificate.PublicKey)
	}
	if _, err := ValidateServer(issued.CertPEM, VerifyOptions{Root: rootPEM, ServerName: "mesh.alceacore.ru"}); err != nil {
		t.Fatalf("the chain must verify: %v", err)
	}
	if _, ok := root.Cert.PublicKey.(*ecdsa.PublicKey); !ok {
		t.Error("the root key must be ecdsa as well")
	}
}

func TestCreateRootAndLoad(t *testing.T) {
	root, certPEM, key, err := CreateRoot("AlceaMesh Test Root", 10)
	if err != nil {
		t.Fatalf("CreateRoot: %v", err)
	}
	if !root.Cert.IsCA || root.Cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		t.Errorf("the root must be a CA able to sign certificates: %+v", root.Cert.KeyUsage)
	}
	if root.Cert.NotAfter.Before(time.Now().AddDate(9, 0, 0)) {
		t.Errorf("the root must live for about ten years, got %s", root.Cert.NotAfter)
	}

	keyPEM, err := EncodePrivateKey(key, testPassphrase)
	if err != nil {
		t.Fatalf("EncodePrivateKey: %v", err)
	}
	if !strings.Contains(string(keyPEM), envelopeType) {
		t.Errorf("an encrypted key must use the %q block", envelopeType)
	}
	if bytes.Contains(keyPEM, rawKeyBytes(t, key)) {
		t.Error("the encrypted file must not contain the raw key")
	}

	loaded, err := LoadRoot(certPEM, keyPEM, testPassphrase)
	if err != nil {
		t.Fatalf("LoadRoot: %v", err)
	}
	if !loaded.Cert.Equal(root.Cert) {
		t.Error("the loaded root must match")
	}

	if _, err := LoadRoot(certPEM, keyPEM, "другой-пароль"); !errors.Is(err, ErrWrongPassphrase) {
		t.Errorf("a wrong passphrase: err = %v, want ErrWrongPassphrase", err)
	}
	if _, err := LoadRoot(certPEM, keyPEM, ""); !errors.Is(err, ErrPassphraseRequired) {
		t.Errorf("no passphrase: err = %v, want ErrPassphraseRequired", err)
	}
}

func TestLeafCertificateValidatesAgainstTheRoot(t *testing.T) {
	root, rootPEM, _, err := CreateRoot("AlceaMesh Test Root", 10)
	if err != nil {
		t.Fatalf("CreateRoot: %v", err)
	}

	issued, err := root.IssueServer(ServerOptions{
		DNSNames: []string{"mesh.alceacore.ru"},
		IPs:      []net.IP{net.ParseIP("10.66.66.1")},
		Years:    1,
	})
	if err != nil {
		t.Fatalf("IssueServer: %v", err)
	}
	if !strings.Contains(string(issued.KeyPEM), plainKeyType) {
		t.Error("a server key must be a plain PEM so the service can read it")
	}

	leaf, err := ValidateServer(issued.CertPEM, VerifyOptions{Root: rootPEM, ServerName: "mesh.alceacore.ru"})
	if err != nil {
		t.Fatalf("ValidateServer: %v", err)
	}
	if len(leaf.DNSNames) != 1 || leaf.DNSNames[0] != "mesh.alceacore.ru" {
		t.Errorf("DNS names = %v", leaf.DNSNames)
	}
	if len(leaf.IPAddresses) != 1 || leaf.IPAddresses[0].String() != "10.66.66.1" {
		t.Errorf("IP addresses = %v", leaf.IPAddresses)
	}
	if len(leaf.ExtKeyUsage) != 1 || leaf.ExtKeyUsage[0] != x509.ExtKeyUsageServerAuth {
		t.Errorf("extended key usage = %v", leaf.ExtKeyUsage)
	}

	if _, err := ValidateServer(issued.CertPEM, VerifyOptions{Root: rootPEM, ServerName: "другой.домен"}); err == nil {
		t.Error("a certificate must not validate for another name")
	}
	if _, err := ValidateServer(issued.CertPEM, VerifyOptions{
		Root:       rootPEM,
		ServerName: "mesh.alceacore.ru",
		At:         time.Now().AddDate(2, 0, 0),
	}); err == nil {
		t.Error("an expired certificate must not validate")
	}

	other, otherPEM, _, err := CreateRoot("Чужой корень", 10)
	if err != nil {
		t.Fatalf("CreateRoot: %v", err)
	}
	_ = other
	if _, err := ValidateServer(issued.CertPEM, VerifyOptions{Root: otherPEM, ServerName: "mesh.alceacore.ru"}); err == nil {
		t.Error("a certificate from another root must not validate")
	}
}

func TestIssueServerKeyAlgorithms(t *testing.T) {
	root, rootPEM, _, err := CreateRoot("AlceaMesh Test Root", 10)
	if err != nil {
		t.Fatalf("CreateRoot: %v", err)
	}

	cases := []struct {
		name      string
		algorithm string
		wantECDSA bool
		wantBits  int
	}{
		{"default is ecdsa", "", true, 256},
		{"ecdsa explicitly", KeyAlgorithmECDSA, true, 256},
		{"ed25519 on request", KeyAlgorithmEd25519, false, 0},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			issued, err := root.IssueServer(ServerOptions{
				DNSNames:     []string{"mesh.alceacore.ru"},
				KeyAlgorithm: test.algorithm,
			})
			if err != nil {
				t.Fatalf("IssueServer: %v", err)
			}

			leaf, err := ValidateServer(issued.CertPEM, VerifyOptions{Root: rootPEM, ServerName: "mesh.alceacore.ru"})
			if err != nil {
				t.Fatalf("the leaf must chain to our root: %v", err)
			}

			if test.wantECDSA {
				public, ok := leaf.PublicKey.(*ecdsa.PublicKey)
				if !ok {
					t.Fatalf("public key = %T, want ecdsa (browsers cannot use ed25519)", leaf.PublicKey)
				}
				if public.Curve.Params().BitSize != test.wantBits {
					t.Errorf("curve = %d bits, want %d", public.Curve.Params().BitSize, test.wantBits)
				}
			} else if _, ok := leaf.PublicKey.(ed25519.PublicKey); !ok {
				t.Errorf("public key = %T, want ed25519", leaf.PublicKey)
			}

			if leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
				t.Error("the leaf must be usable for a TLS handshake (digitalSignature)")
			}
			if len(issued.KeyPEM) == 0 {
				t.Error("a plain PEM key must be written for the service")
			}
		})
	}

	if _, err := root.IssueServer(ServerOptions{
		DNSNames:     []string{"mesh.alceacore.ru"},
		KeyAlgorithm: "rsa-4096",
	}); err == nil {
		t.Error("an unknown key algorithm must be refused")
	}
}

func TestIssueServerNeedsSANs(t *testing.T) {
	root, _, _, err := CreateRoot("Root", 10)
	if err != nil {
		t.Fatalf("CreateRoot: %v", err)
	}
	if _, err := root.IssueServer(ServerOptions{}); err == nil {
		t.Error("a certificate without SANs must be rejected")
	}
}
