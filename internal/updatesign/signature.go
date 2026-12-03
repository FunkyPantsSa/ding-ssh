// Package updatesign defines the update manifest signature format shared by CI and the updater.
package updatesign

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/pem"
	"fmt"
)

// PublicKeyPEM is the release trust root. Never load a replacement from a mirror.
//
//go:embed public-key.pem
var PublicKeyPEM []byte

func ParsePublicKey(data []byte) (ed25519.PublicKey, error) {
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("expected one PEM public key")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse public key: %w", err)
	}
	publicKey, ok := key.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("update key must use Ed25519")
	}
	return publicKey, nil
}

func ParsePrivateKey(data []byte) (ed25519.PrivateKey, error) {
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("expected one unencrypted PKCS#8 PEM private key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	privateKey, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("update key must use Ed25519")
	}
	return privateKey, nil
}

// SignatureName addresses the signature by the exact manifest bytes. This avoids
// mixing two releases when update.json and a mutable .sig are cached separately.
func SignatureName(manifest []byte) string {
	hash := sha256.Sum256(manifest)
	return "update-" + hex.EncodeToString(hash[:]) + ".sig"
}
