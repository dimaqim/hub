package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const autoDownloadLabel = "local.familyhub.worker"
const autoDownloadInterval = 5 * time.Minute

// Serialize read-modify-write operations so service setup preserves Drive and Telegram settings.
func updateSettings(change func(*Settings)) error {
	release, err := lock("settings", false)
	if err != nil {
		return err
	}
	defer release()
	s := Settings{Interval: 300}
	if err = read("settings.json", &s); err != nil && !os.IsNotExist(err) {
		return err
	}
	before := s
	change(&s)
	if s == before {
		return nil
	}
	return write("settings.json", s)
}

func initializeAutoDownloads() error {
	return updateSettings(func(s *Settings) {
		// This release enables automatic downloads once. Subsequent explicit opt-outs survive updates.
		if !s.AutoConfigured {
			s.Auto = true
			s.AutoConfigured = true
		}
	})
}

func autoDownloadPlist(exe string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>worker-auto</string></array>
<key>RunAtLoad</key><true/>
<key>StartInterval</key><integer>60</integer>
<key>ProcessType</key><string>Background</string>
<key>LowPriorityIO</key><true/>
<key>StandardErrorPath</key><string>%s</string>
<key>StandardOutPath</key><string>%s</string>
</dict></plist>`, autoDownloadLabel, xmlEsc(exe), xmlEsc(filepath.Join(base, "worker.log")), xmlEsc(filepath.Join(base, "worker.log")))
}

func autoLaunchctl(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("Служба автозагрузки: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

func ensureAutoDownloadService() error {
	if runtime.GOOS != "darwin" || os.Getenv("FH_TEST_HOME") != "" {
		return nil
	}
	app := appPath()
	exe := filepath.Join(app, "Contents", "MacOS", "familyhub-engine")
	if app != "/Applications/Family Hub.app" || !fileExists(exe) {
		return errors.New("Перенесите Hub в папку «Программы»")
	}
	release, err := lock("auto-service", false)
	if err != nil {
		return err
	}
	defer release()
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	target := domain + "/" + autoDownloadLabel
	desired := []byte(autoDownloadPlist(exe))
	existing, err := os.ReadFile(agentPath())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	loaded := autoLaunchctl("print", target) == nil
	if loaded && bytes.Equal(existing, desired) {
		return nil
	}
	// Never unload an older service while it is delivering a movie or copying to USB.
	workerRelease, err := lock("worker", true)
	if err != nil {
		return errors.New("Служба будет настроена после окончания текущей загрузки")
	}
	defer workerRelease()
	if loaded {
		if err = autoLaunchctl("bootout", target); err != nil {
			return err
		}
	}
	if err = os.MkdirAll(filepath.Dir(agentPath()), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(agentPath(), desired, 0600); err != nil {
		return err
	}
	if err = autoLaunchctl("enable", target); err != nil {
		return err
	}
	return autoLaunchctl("bootstrap", domain, agentPath())
}

func autoSetup(on bool) error {
	if runtime.GOOS != "darwin" {
		return errors.New("Только для macOS")
	}
	if err := updateSettings(func(s *Settings) { s.Auto = on; s.AutoConfigured = true }); err != nil {
		return err
	}
	// A running transfer finishes normally. Future scheduled checks respect the saved switch.
	if on {
		_ = os.Remove(filepath.Join(base, "auto-last-success.json"))
	}
	err := ensureAutoDownloadService()
	saveAutoServiceError(err)
	return err
}

func saveAutoServiceError(err error) {
	path := filepath.Join(base, "auto-service-error.txt")
	if err == nil {
		_ = os.Remove(path)
		return
	}
	_ = os.WriteFile(path, []byte(err.Error()), 0600)
}

func configureAutoDownloads() {
	if runtime.GOOS != "darwin" || os.Getenv("FH_TEST_HOME") != "" {
		return
	}
	// Service repair runs independently of the UI and keeps retrying after transient launchd failures.
	for {
		err := initializeAutoDownloads()
		if err == nil {
			err = ensureAutoDownloadService()
		}
		saveAutoServiceError(err)
		time.Sleep(time.Minute)
	}
}

func automaticDownloadDue(now time.Time) bool {
	var last int64
	if read("auto-last-success.json", &last) != nil {
		return true
	}
	elapsed := now.Unix() - last
	return elapsed < 0 || elapsed >= int64(autoDownloadInterval/time.Second)
}

func runAutomaticDownload() {
	if !config().Auto || !fileExists(conf()) || !fileExists(rclone()) || !automaticDownloadDue(time.Now()) {
		return
	}
	release, err := lock("worker", true)
	if err != nil {
		return
	}
	defer release()
	// Recheck after acquiring the shared lock so manual downloads and updates cannot race a scan.
	if !config().Auto || !automaticDownloadDue(time.Now()) {
		return
	}
	err = workerLocked()
	if err != nil {
		stat(Status{State: "error", Message: err.Error() + " Повторим автоматически."})
		return
	}
	if statusNow().State == "error" {
		return
	}
	_ = write("auto-last-success.json", time.Now().Unix())
}

func autoDownloadStatus() string {
	if !config().Auto {
		return "Автозагрузка выключена"
	}
	if b, err := os.ReadFile(filepath.Join(base, "auto-service-error.txt")); err == nil && len(b) > 0 {
		return string(b)
	}
	if !fileExists(conf()) || !fileExists(rclone()) {
		return "Подключите Google Drive — затем фильмы будут скачиваться автоматически"
	}
	if !fileExists(agentPath()) {
		return "Подготавливаем автоматическую загрузку…"
	}
	return "Включена · проверка каждые 5 минут · при ошибке повтор через минуту"
}
