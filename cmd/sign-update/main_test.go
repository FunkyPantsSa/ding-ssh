package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"ding-ssh/internal/updatesign"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func testKeys(t *testing.T) (ed25519.PublicKey, []byte, []byte) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return pub, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
}

func TestSignManifestProducesVerifiableArtifacts(t *testing.T) {
	pub, privatePEM, publicPEM := testKeys(t)
	data := []byte("{\n  \"channel\": \"dev\"\n}\n")
	file := filepath.Join(t.TempDir(), "update.json")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := signManifest(file, privatePEM, publicPEM); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{file + ".sig", filepath.Join(filepath.Dir(file), updatesign.SignatureName(data))} {
		sig, err := os.ReadFile(name)
		if err != nil || !ed25519.Verify(pub, data, sig) {
			t.Fatalf("invalid published signature: %v", err)
		}
		if ed25519.Verify(pub, append(data, ' '), sig) {
			t.Fatal("accepted changed bytes")
		}
	}
	unchanged, err := os.ReadFile(file)
	if err != nil || string(unchanged) != string(data) {
		t.Fatal("signer modified the manifest")
	}
}

func TestSignManifestRejectsMissingOrMismatchedKey(t *testing.T) {
	_, privatePEM, _ := testKeys(t)
	_, _, otherPublicPEM := testKeys(t)
	file := filepath.Join(t.TempDir(), "update.json")
	if err := os.WriteFile(file, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range [][]byte{nil, []byte("invalid PEM"), privatePEM} {
		if err := signManifest(file, key, otherPublicPEM); err == nil {
			t.Fatal("signed with missing or mismatched key")
		}
	}
	if _, err := os.Stat(file + ".sig"); !os.IsNotExist(err) {
		t.Fatal("published a signature after a key error")
	}
}
