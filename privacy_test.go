package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A redirect to plain http:// must never carry the key or the data.
func TestRedirectNeverLeavesHTTPS(t *testing.T) {
	for _, code := range []int{302, 307, 308} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://plain.example/x", code)
		}))
		a := NewApp(t.TempDir())
		sent := false
		a.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "plain.example" {
				sent = true
			}
			return http.DefaultTransport.RoundTrip(r)
		})
		r := a.post(srv.URL, "secret-key", []byte(`{"a":1}`))
		srv.Close()
		if sent || r.Status != 0 || !strings.Contains(r.Text, "left HTTPS") {
			t.Fatalf("%d: sent=%v, %+v", code, sent, r)
		}
	}
}

// A redirect that stays secure still works.
func TestSecureRedirectStillWorks(t *testing.T) {
	var got string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/new" {
			http.Redirect(w, r, "/new", http.StatusTemporaryRedirect)
			return
		}
		b, _ := io.ReadAll(r.Body)
		got = r.Header.Get("Authorization") + " " + string(b)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	a := NewApp(t.TempDir())
	a.http.Transport = srv.Client().Transport
	if r := a.post(srv.URL+"/old", "k", []byte("body")); r.Status != 200 || got != "Bearer k body" {
		t.Fatalf("%+v, got %q", r, got)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Paused: nothing at all reaches the server. Resumed: syncing carries on.
func TestPauseSendsNothing(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	}))
	defer srv.Close()
	t.Setenv("MOGGER_AUDIT_TOKEN", "officer-key")
	game := contestFolder(t, map[string]string{"ACCT1": pcSaved(pcTriss)})
	write(t, filepath.Join(game, "WTF", "Account", "ACCT1", "SavedVariables", "MoggerBankOS.lua"), bankSaved)
	a := NewApp(filepath.Join(t.TempDir(), "data"))
	if err := a.SaveConfig(&Config{APIURL: srv.URL, WowFolders: []string{game}}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetPaused(true); err != nil {
		t.Fatal(err)
	}
	st, err := a.Pass(true)
	if err != nil || hits != 0 {
		t.Fatalf("paused, yet %d requests (%v)", hits, err)
	}
	if st.Waiting() == 0 {
		t.Fatal("records must still be kept on the PC while paused")
	}
	if _, _, err := a.UploadFile("any.json"); err == nil || hits != 0 {
		t.Fatalf("a file can't be sent while paused: %v, %d requests", err, hits)
	}
	c, _ := a.LoadConfig()
	if v := a.View(c, st); v.Headline != "Syncing paused" {
		t.Fatalf("view: %+v", v)
	}
	if err := a.SetPaused(false); err != nil {
		t.Fatal(err)
	}
	if _, _ = a.Pass(true); hits == 0 {
		t.Fatal("resumed, yet nothing was sent")
	}
}

// The calendar sync and member access don't say more about the PC than they need.
func TestSendsLessAboutThePC(t *testing.T) {
	t.Setenv("USERNAME", "nick-windows")
	host, _ := os.Hostname()
	bodies := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies[r.URL.Path] = string(b)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": "active", "token": "member-key"})
	}))
	defer srv.Close()
	t.Setenv("MOGGER_AUDIT_TOKEN", "")
	game := contestFolder(t, map[string]string{"ACCT1": pcSaved(pcTriss)})
	a := NewApp(filepath.Join(t.TempDir(), "data"))
	if err := a.SaveConfig(&Config{APIURL: srv.URL, WowFolders: []string{game}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Pass(true); err != nil {
		t.Fatal(err)
	}
	if bodies[MemberRoute] == "" || strings.Contains(bodies[MemberRoute], "nick-windows") {
		t.Fatalf("member access: %q", bodies[MemberRoute])
	}
	if s := bodies[AddonSyncRoute]; s == "" || strings.Contains(s, "nick-windows") || !strings.Contains(s, `"bridgeName":"`+AppName+`"`) {
		t.Fatalf("calendar sync: %q", s)
	}
	text, feed := readFeed(t, game)
	if _, has := feed["bridge"]; has || (len(host) > 4 && strings.Contains(text, host)) {
		t.Fatalf("the feed goes to guildmates and must not name the PC:\n%s", text)
	}
}

// The setup notice names the policy, and the policy ships with the source.
func TestPrivacyPolicyExists(t *testing.T) {
	data, err := os.ReadFile("PRIVACY.md")
	if err != nil || !strings.HasSuffix(PrivacyURL, "/PRIVACY.md") || !strings.Contains(PrivacyNotice, PrivacyURL) {
		t.Fatalf("privacy policy: %v", err)
	}
	for _, want := range []string{"Pause syncing", "Windows user name", "chat"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("PRIVACY.md doesn't mention %q", want)
		}
	}
}
