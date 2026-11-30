// Package updsig signs and verifies Mogger Audit updates.
//
// A release is described by latest.json. Its signature is Ed25519 over the version and
// the exe's SHA-256 together, so a valid signature can't be moved to another file or
// relabelled as another version. The app holds only the public key.
package updsig

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

const context = "mogger-audit-update-v1"

// Release is latest.json, published beside the exe in each GitHub release.
type Release struct {
	Version   string `json:"version"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
	Notes     string `json:"notes,omitempty"`
}

// Message is exactly what gets signed.
func Message(version, sha256hex string) []byte {
	return []byte(context + "\nversion=" + version + "\nsha256=" + strings.ToLower(sha256hex) + "\n")
}

func GenerateKey() (publicB64, privateB64 string, err error) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(pub), base64.StdEncoding.EncodeToString(priv.Seed()), nil
}

func ParsePublicKey(b64 string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("not a Mogger Audit public key")
	}
	return ed25519.PublicKey(b), nil
}

func ParsePrivateKey(b64 string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(b) != ed25519.SeedSize {
		return nil, errors.New("not a Mogger Audit private key")
	}
	return ed25519.NewKeyFromSeed(b), nil
}

func Sign(priv ed25519.PrivateKey, version, sha256hex string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, Message(version, sha256hex)))
}

// Verify checks the release's signature with the public key built into the app.
func Verify(publicB64 string, r Release) error {
	pub, err := ParsePublicKey(publicB64)
	if err != nil {
		return err
	}
	if _, err := hex.DecodeString(r.SHA256); err != nil || len(r.SHA256) != 64 {
		return errors.New("the release has no valid SHA-256")
	}
	if _, err := ParseVersion(r.Version); err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(r.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(pub, Message(r.Version, r.SHA256), sig) {
		return errors.New("the release signature is not valid")
	}
	return nil
}

// FileSHA256 returns a file's SHA-256 and size.
func FileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// ParseVersion reads "2.1.0" (a leading v is allowed) as numbers.
func ParseVersion(v string) ([]int, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	parts := strings.Split(v, ".")
	if v == "" || len(parts) > 4 {
		return nil, fmt.Errorf("%q is not a version like 2.1.0", v)
	}
	out := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("%q is not a version like 2.1.0", v)
		}
		out[i] = n
	}
	return out, nil
}

// Newer reports whether version a is newer than b. Unreadable versions are never newer.
func Newer(a, b string) bool {
	x, err1 := ParseVersion(a)
	y, err2 := ParseVersion(b)
	if err1 != nil || err2 != nil {
		return false
	}
	for i := 0; i < len(x) || i < len(y); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return p > q
		}
	}
	return false
}
