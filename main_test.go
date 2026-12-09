package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFolderAndPaths(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	id, e := folderID("https://drive.google.com/drive/folders/12345_abcdEF?usp=sharing")
	if e != nil || id != "12345_abcdEF" {
		t.Fatal(id, e)
	}
	for _, p := range []string{"../outside.mkv", "/etc/passwd", "a/../../b", ".familyhub-part-a"} {
		if _, e := safePath(p); e == nil {
			t.Fatalf("accepted %s", p)
		}
	}
	p, e := safePath("Во все тяжкие/Сезон 1/Серия 01.mkv")
	if e != nil || !strings.HasPrefix(p, library) {
		t.Fatal(p, e)
	}
	os.Symlink("/tmp", filepath.Join(library, "bad"))
	if _, e := safePath("bad/file.mkv"); e == nil {
		t.Fatal("symlink accepted")
	}
}
func TestDeliveryLedger(t *testing.T) {
	f := RemoteFile{Path: "Во все тяжкие/Сезон 1/Серия 01.mkv", ID: "abc", Size: 3, Hashes: map[string]string{"MD5": "900150983cd24fb0d6963f7d28e17f72"}}
	m := map[string]Delivery{keyOf(f): {Path: f.Path, ID: f.ID, Size: f.Size, Hash: hashOf(f)}}
	if !already(m, f) {
		t.Fatal("same file not skipped")
	}
	f.ID = "xyz"
	if !already(m, f) {
		t.Fatal("same bytes at same path not skipped")
	}
	f.Path = "Серия 02.mkv"
	if already(m, f) {
		t.Fatal("distinct path suppressed")
	}
}
func TestLocalAPI(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	p := filepath.Join(library, "Фильм.mp4")
	os.WriteFile(p, []byte("abc"), 0600)
	u, close, e := serve()
	if e != nil {
		t.Fatal(e)
	}
	defer close()
	r, e := http.Get(u + "api/state")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Body.Close()
	var v struct{ Movies []Media }
	if e = json.NewDecoder(r.Body).Decode(&v); e != nil || len(v.Movies) != 1 {
		t.Fatal(e, v)
	}
	req, _ := http.NewRequest("POST", u+"api/action", strings.NewReader(`{"action":"progress","path":"Фильм.mp4","progress":{"position":10,"duration":100}}`))
	req.Header.Set("X-Family-Hub", "1")
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if progressMap()["Фильм.mp4"].Position != 10 {
		t.Fatal("progress missing")
	}
	req, _ = http.NewRequest("POST", u+"api/action", strings.NewReader(`{"action":"download"}`))
	resp, e = http.DefaultClient.Do(req)
	if e != nil || resp.StatusCode != 403 {
		t.Fatal("unauthorized action accepted")
	}
	resp.Body.Close()
}
func TestWorkerDelivery(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	os.MkdirAll(filepath.Dir(rclone()), 0700)
	os.WriteFile(conf(), []byte("mock"), 0600)
	script := `#!/bin/sh
shift 2
case "$1" in
lsjson) printf '%s' '[{"Path":"Сериалы/Во все тяжкие/Сезон 1/Серия 01.mkv","ID":"a","Size":3,"Hashes":{"MD5":"900150983cd24fb0d6963f7d28e17f72"}}]' ;;
copyto) printf 'abc' > "$3" ;;
*) exit 1 ;;
esac
`
	os.WriteFile(rclone(), []byte(script), 0700)
	if e := worker(); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(library, "Сериалы", "Во все тяжкие", "Сезон 1", "Серия 01.mkv")
	b, e := os.ReadFile(p)
	if e != nil || string(b) != "abc" {
		t.Fatal(e, string(b))
	}
	os.Remove(p)
	if e := worker(); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("download repeated after deletion")
	}
	var m map[string]Delivery
	if e = read("deliveries.json", &m); e != nil || len(m) != 1 {
		t.Fatal(e, m)
	}
}

func TestFastUpdateRequest(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	dir := filepath.Join(base, "updater")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "fast-check")
	request := filepath.Join(dir, "check-now")
	if fastUpdatePollInterval != 10*time.Second {
		t.Fatal("incorrect fast polling interval")
	}
	if queueFastUpdateCheck() {
		t.Fatal("triggered while disabled")
	}
	if err := os.WriteFile(marker, []byte("1"), 0600); err != nil {
		t.Fatal(err)
	}
	if queueFastUpdateCheck() {
		t.Fatal("triggered without installed updater")
	}
	if err := os.WriteFile(filepath.Join(dir, "hub-updater"), []byte("mock"), 0700); err != nil {
		t.Fatal(err)
	}
	if !queueFastUpdateCheck() {
		t.Fatal("fast mode did not request update")
	}
	if b, err := os.ReadFile(request); err != nil || string(b) != "1" {
		t.Fatal("missing update request", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(request); err != nil {
		t.Fatal(err)
	}
	if queueFastUpdateCheck() || fileExists(request) {
		t.Fatal("disabled mode still requests updates")
	}
}

func TestDriveOAuthValidation(t *testing.T) {
	id := "123456789-test.apps.googleusercontent.com"
	secret := "GOCSPX-test_secret"
	if err := validateDriveOAuth(id, secret); err != nil {
		t.Fatal(err)
	}
	for _, v := range [][2]string{{"", secret}, {id, ""}, {"not-google", secret}, {id, "bad\nsecret"}, {id, "bad secret"}} {
		if validateDriveOAuth(v[0], v[1]) == nil {
			t.Fatal("invalid credentials accepted")
		}
	}
}

func TestDriveOAuthSetup(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	if err := os.MkdirAll(filepath.Dir(rclone()), 0700); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
conf="$2"
shift 2
case "$1" in
config)
  case " $* " in
  *" scope drive.readonly "*" client_id 123456789-test.apps.googleusercontent.com client_secret GOCSPX-test_secret "*) printf '[family]\ntype = drive\n' > "$conf" ;;
  *) exit 1 ;;
  esac ;;
lsjson) test -f "$conf" ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(rclone(), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	s := Settings{Folder: "12345_abcdEF"}
	if err := setup(s, "123456789-test.apps.googleusercontent.com", "GOCSPX-test_secret"); err != nil {
		t.Fatal(err)
	}
	if config().Folder != s.Folder || !fileExists(conf()) {
		t.Fatal("remote not configured")
	}
	before, err := os.ReadFile(conf())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(rclone(), []byte("#!/bin/sh\necho rate_limit_exceeded >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = setup(s, "123456789-test.apps.googleusercontent.com", "GOCSPX-test_secret"); err == nil || !strings.Contains(err.Error(), "Google ограничил") {
		t.Fatal("expected rate limit error", err)
	}
	after, err := os.ReadFile(conf())
	if err != nil || string(before) != string(after) {
		t.Fatal("existing remote overwritten after failed auth")
	}
}
