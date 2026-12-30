package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadQueueReportsVerifiedFilesAndFailures(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	if err := os.MkdirAll(filepath.Dir(rclone()), 0700); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nshift 2\nprintf abc > \"$3\"\n"
	if err := os.WriteFile(rclone(), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	files := []RemoteFile{
		{Path: "Шерлок — тест/1 сезон/Серия 1.mp4", Size: 3, Hashes: map[string]string{"MD5": "900150983cd24fb0d6963f7d28e17f72"}},
		{Path: "Повреждённый.mp4", Size: 3, Hashes: map[string]string{"MD5": "00000000000000000000000000000000"}},
	}
	ledger := map[string]Delivery{}
	completed, failed, _, items := downloadQueue(context.Background(), files, map[string]int{}, ledger)
	if completed != 1 || failed != 1 || len(items) != 2 || items[0].State != "done" || items[1].State != "error" || items[1].Message == "" {
		t.Fatalf("unexpected result: %d %d %+v", completed, failed, items)
	}
	if len(ledger) != 1 {
		t.Fatalf("unverified delivery recorded: %+v", ledger)
	}
	bad, _ := localMediaRel(files[1].Path)
	p, _ := safePath(bad)
	if fileExists(p) {
		t.Fatal("corrupt video was published")
	}
	var status Status
	if err := read("status.json", &status); err != nil || len(status.Items) != 2 || status.Items[0].State != "done" {
		t.Fatalf("download results not persisted: %+v %v", status, err)
	}
	good, _ := localMediaRel(files[0].Path)
	target, _ := safePath(good)
	if err := os.WriteFile(target, []byte("xyz"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := deliverFile(context.Background(), files[0], false, func(string, int64, int64) {}); err == nil {
		t.Fatal("different existing file accepted")
	}
	b, _ := os.ReadFile(target)
	if string(b) != "xyz" {
		t.Fatal("existing video overwritten")
	}
}

func TestDownloadRemainsHiddenUntilChecksumVerification(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	os.MkdirAll(filepath.Dir(rclone()), 0700)
	os.WriteFile(rclone(), []byte("#!/bin/sh\nshift 2\nprintf abc > \"$3\"\n"), 0700)
	f := RemoteFile{Path: "Тест.mp4", Size: 3, Hashes: map[string]string{"MD5": "900150983cd24fb0d6963f7d28e17f72"}}
	rel, _ := localMediaRel(f.Path)
	target, _ := safePath(rel)
	verified := false
	err := deliverFile(context.Background(), f, false, func(phase string, n, delta int64) {
		if phase == "verifying" {
			verified = true
			if n != 3 || fileExists(target) || len(movies()) != 0 {
				t.Error("video visible before verification")
			}
		}
	})
	if err != nil || !verified || !fileExists(target) {
		t.Fatalf("missing verified video: %v %v", err, verified)
	}
}
