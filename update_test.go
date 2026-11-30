package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"moggeraudit/updsig"
)

type updateFixture struct {
	app     *App
	srv     *httptest.Server
	release updsig.Release
	exe     []byte
	served  []byte // what the server hands out as the exe
	priv    string
}

func newUpdateFixture(t *testing.T, version string) *updateFixture {
	t.Helper()
	pub, priv, err := updsig.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	fx := &updateFixture{app: NewApp(t.TempDir()), priv: priv, exe: bytes.Repeat([]byte("MZ new exe "), 1000)}
	fx.served = fx.exe
	mux := http.NewServeMux()
	// /releases/latest/download/latest.json redirects, as GitHub does.
	mux.HandleFunc("/owner/repo/releases/latest/download/latest.json", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/asset/latest.json", http.StatusFound)
	})
	mux.HandleFunc("/asset/latest.json", func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(fx.release) })
	mux.HandleFunc("/asset/MoggerAudit.exe", func(w http.ResponseWriter, r *http.Request) { w.Write(fx.served) })
	fx.srv = httptest.NewServer(mux)
	t.Cleanup(fx.srv.Close)

	oldRepo, oldKey, oldURL, oldVersion := UpdateRepo, UpdatePublicKey, latestURL, Version
	UpdateRepo, UpdatePublicKey, Version = "owner/repo", pub, "2.1.0"
	latestURL = func() string { return fx.srv.URL + "/owner/repo/releases/latest/download/latest.json" }
	t.Cleanup(func() { UpdateRepo, UpdatePublicKey, latestURL, Version = oldRepo, oldKey, oldURL, oldVersion })

	fx.sign(version, priv)
	return fx
}

func (fx *updateFixture) sign(version, privB64 string) {
	priv, _ := updsig.ParsePrivateKey(privB64)
	sum := sha256.Sum256(fx.exe)
	hexSum := hex.EncodeToString(sum[:])
	fx.release = updsig.Release{Version: version, URL: fx.srv.URL + "/asset/MoggerAudit.exe", SHA256: hexSum, Size: int64(len(fx.exe)), Signature: updsig.Sign(priv, version, hexSum)}
}

func TestUpdateInstallsSignedNewerRelease(t *testing.T) {
	fx := newUpdateFixture(t, "2.2.0")
	r, err := fx.app.CheckUpdate()
	if err != nil || r == nil || r.Version != "2.2.0" {
		t.Fatalf("check: %v %v", r, err)
	}
	path, err := fx.app.DownloadUpdate(r)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !bytes.Equal(got, fx.exe) {
		t.Fatal("downloaded exe differs")
	}
}

func TestUpdateIgnoresSameAndOlder(t *testing.T) {
	for _, v := range []string{"2.1.0", "2.0.9", "1.9.0"} {
		fx := newUpdateFixture(t, v)
		if r, err := fx.app.CheckUpdate(); r != nil || err != nil {
			t.Fatalf("%s: offered %v (%v); an old signed release must not install", v, r, err)
		}
	}
}

func TestUpdateRefusesRelabelledVersion(t *testing.T) {
	fx := newUpdateFixture(t, "2.1.1")
	fx.release.Version = "9.0.0" // a real signature, moved to a bigger number
	if r, err := fx.app.CheckUpdate(); r != nil || err == nil || !strings.Contains(err.Error(), "signature") {
		t.Fatalf("relabelled release accepted: %v %v", r, err)
	}
}

func TestUpdateRefusesOtherKey(t *testing.T) {
	fx := newUpdateFixture(t, "2.2.0")
	_, other, _ := updsig.GenerateKey()
	fx.sign("2.2.0", other)
	if r, err := fx.app.CheckUpdate(); r != nil || err == nil {
		t.Fatalf("release signed by another key accepted: %v %v", r, err)
	}
}

func TestUpdateRefusesTamperedDownload(t *testing.T) {
	fx := newUpdateFixture(t, "2.2.0")
	r, err := fx.app.CheckUpdate()
	if err != nil {
		t.Fatal(err)
	}
	fx.served = append(bytes.Repeat([]byte("MZ bad exe "), 999), []byte("12345678901")...) // same size, other bytes
	if _, err := fx.app.DownloadUpdate(r); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("tampered exe accepted: %v", err)
	}
	entries, _ := os.ReadDir(fx.app.updateDir())
	if len(entries) != 0 {
		t.Fatalf("tampered download left behind: %v", entries)
	}
}

func TestUpdateNotConfigured(t *testing.T) {
	old := UpdateRepo
	UpdateRepo = ""
	defer func() { UpdateRepo = old }()
	if _, err := NewApp(t.TempDir()).CheckUpdate(); err == nil {
		t.Fatal("a local build must not update")
	}
}

func TestVersionOrder(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		newer bool
	}{
		{"2.1.0", "2.0.0", true}, {"2.10.0", "2.9.9", true}, {"v2.1", "2.0.9", true}, {"2.1.0", "2.1", false},
		{"2.1.0.1", "2.1.0", true}, {"2.0.0", "2.1.0", false}, {"x", "1.0", false}, {"2.1.0-beta", "2.0", false},
	} {
		if got := updsig.Newer(c.a, c.b); got != c.newer {
			t.Errorf("Newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}
