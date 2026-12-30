package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAutoDownloadMigrationPreservesSettingsAndOptOut(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	original := Settings{Folder: "family-folder", Chat: "123", Token: "secret", Interval: 300}
	if err := write("settings.json", original); err != nil {
		t.Fatal(err)
	}
	if err := initializeAutoDownloads(); err != nil {
		t.Fatal(err)
	}
	s := config()
	if !s.Auto || !s.AutoConfigured || s.Folder != original.Folder || s.Token != original.Token {
		t.Fatalf("settings lost: %+v", s)
	}
	if err := updateSettings(func(s *Settings) { s.Auto = false }); err != nil {
		t.Fatal(err)
	}
	if err := initializeAutoDownloads(); err != nil {
		t.Fatal(err)
	}
	if config().Auto {
		t.Fatal("explicit opt-out was overridden")
	}
	os.WriteFile(filepath.Join(base, "settings.json"), []byte("{broken"), 0600)
	if initializeAutoDownloads() == nil {
		t.Fatal("corrupt settings silently replaced")
	}
}

func TestAutoDownloadAgentIsLoginTriggeredAndRetries(t *testing.T) {
	pl := autoDownloadPlist("/Applications/A & B.app/Contents/MacOS/engine")
	for _, want := range []string{"A &amp; B.app", "worker-auto", "<key>RunAtLoad</key><true/>", "<key>StartInterval</key><integer>60</integer>", "<key>ProcessType</key><string>Background</string>"} {
		if !strings.Contains(pl, want) {
			t.Fatalf("missing %s", want)
		}
	}
}

func TestAutomaticDownloadRetriesOutageAndAvoidsDuplicates(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	initializeAutoDownloads()
	os.MkdirAll(filepath.Dir(rclone()), 0700)
	os.WriteFile(conf(), []byte("mock"), 0600)
	os.WriteFile(rclone(), []byte("#!/bin/sh\necho 'connection timeout' >&2\nexit 1\n"), 0700)
	runAutomaticDownload()
	if !automaticDownloadDue(time.Now()) {
		t.Fatal("network failure delayed retries for five minutes")
	}
	var status Status
	read("status.json", &status)
	if status.State != "error" || !strings.Contains(status.Message, "автоматически") {
		t.Fatalf("missing retry status: %+v", status)
	}
	script := `#!/bin/sh
shift 2
case "$1" in
lsjson) printf '%s' '[{"Path":"Сериал/1 сезон/Серия 1.mp4","ID":"auto-episode","Size":3,"Hashes":{"MD5":"900150983cd24fb0d6963f7d28e17f72"}}]' ;;
copyto) printf abc > "$3" ;;
*) exit 1 ;;
esac
`
	os.WriteFile(rclone(), []byte(script), 0700)
	release, err := lock("worker", true)
	if err != nil {
		t.Fatal(err)
	}
	runAutomaticDownload()
	release()
	if !automaticDownloadDue(time.Now()) {
		t.Fatal("busy worker consumed scheduled check")
	}
	runAutomaticDownload()
	path := filepath.Join(library, "Сериал", "1 сезон", "Серия 1.mp4")
	if b, err := os.ReadFile(path); err != nil || string(b) != "abc" {
		t.Fatalf("automatic delivery failed: %s %v", b, err)
	}
	if automaticDownloadDue(time.Now()) {
		t.Fatal("success did not throttle scheduled scans")
	}
	// A second scheduled check must neither duplicate nor restore a deliberately removed film.
	os.Remove(path)
	write("auto-last-success.json", time.Now().Add(-6*time.Minute).Unix())
	runAutomaticDownload()
	if fileExists(path) {
		t.Fatal("previously delivered film downloaded again")
	}
	updateSettings(func(s *Settings) { s.Auto = false })
	os.Remove(filepath.Join(base, "auto-last-success.json"))
	runAutomaticDownload()
	if fileExists(path) {
		t.Fatal("disabled service downloaded a film")
	}
}

func TestAutomaticCheckScheduleRecoversClockChanges(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	now := time.Now()
	write("auto-last-success.json", now.Add(time.Hour).Unix())
	if !automaticDownloadDue(now) {
		t.Fatal("future timestamp blocked service")
	}
	write("auto-last-success.json", now.Add(-autoDownloadInterval).Unix())
	if !automaticDownloadDue(now) {
		t.Fatal("scheduled scan not due")
	}
}
