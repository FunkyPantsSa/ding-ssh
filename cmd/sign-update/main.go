// sign-update signs the exact update.json bytes using a PEM Ed25519 private key.
// The private key is read only from UPDATE_SIGNING_PRIVATE_KEY, never from flags.
package main

import (
	"bytes"
	"crypto/ed25519"
	"ding-ssh/internal/updatesign"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

func signManifest(manifestPath string, privatePEM, publicPEM []byte) error {
	privateKey, err := updatesign.ParsePrivateKey(bytes.TrimSpace(privatePEM))
	if err != nil {
		return fmt.Errorf("invalid UPDATE_SIGNING_PRIVATE_KEY (expected an unencrypted Ed25519 PKCS#8 PEM key)")
	}
	publicKey, err := updatesign.ParsePublicKey(bytes.TrimSpace(publicPEM))
	if err != nil {
		return err
	}
	if !privateKey.Public().(ed25519.PublicKey).Equal(publicKey) {
		return fmt.Errorf("UPDATE_SIGNING_PRIVATE_KEY does not match the public key embedded in the updater")
	}
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	if len(manifest) == 0 || len(manifest) > 1024*1024 {
		return fmt.Errorf("manifest must contain 1 to 1048576 bytes")
	}
	signature := ed25519.Sign(privateKey, manifest)
	if !ed25519.Verify(publicKey, manifest, signature) {
		return fmt.Errorf("generated update signature could not be verified")
	}
	// Keep the conventional name for manual verification, and an immutable name
	// for clients whose proxy may cache update.json from an earlier release.
	for _, name := range []string{manifestPath + ".sig", filepath.Join(filepath.Dir(manifestPath), updatesign.SignatureName(manifest))} {
		if err := os.WriteFile(name, signature, 0644); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	manifest := flag.String("manifest", "dist/update.json", "manifest to sign")
	flag.Parse()
	privatePEM := os.Getenv("UPDATE_SIGNING_PRIVATE_KEY")
	if privatePEM == "" {
		fmt.Fprintln(os.Stderr, "UPDATE_SIGNING_PRIVATE_KEY is required; refusing to publish an unsigned update")
		os.Exit(1)
	}
	if err := signManifest(*manifest, []byte(privatePEM), updatesign.PublicKeyPEM); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Update manifest signed and verified against the embedded public key.")
}
