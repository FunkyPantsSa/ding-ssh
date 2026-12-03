package updatesign

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"
)

func TestEmbeddedPublicKey(t *testing.T) {
	key, err := ParsePublicKey(PublicKeyPEM)
	if err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatalf("invalid embedded Ed25519 trust root: %v", err)
	}
}

func TestPEMKeyParsing(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicDER, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	privateDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		t.Fatal(err)
	}
	gotPublic, err := ParsePublicKey(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER}))
	if err != nil || !gotPublic.Equal(publicKey) {
		t.Fatalf("public key: %v", err)
	}
	gotPrivate, err := ParsePrivateKey(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}))
	if err != nil || !gotPrivate.Equal(privateKey) {
		t.Fatalf("private key: %v", err)
	}
	if _, err := ParsePrivateKey(PublicKeyPEM); err == nil {
		t.Fatal("accepted public key as private key")
	}
	if _, err := ParsePublicKey([]byte("not a key")); err == nil {
		t.Fatal("accepted malformed public key")
	}
}

func TestSignatureNameBindsExactBytes(t *testing.T) {
	name := SignatureName([]byte(`{"channel":"dev"}`))
	if name == SignatureName([]byte("{\"channel\":\"dev\"}\n")) {
		t.Fatal("ignored a byte change")
	}
	if !strings.HasPrefix(name, "update-") || len(name) != len("update-")+64+len(".sig") {
		t.Fatal(name)
	}
}
