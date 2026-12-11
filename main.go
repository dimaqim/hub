package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed index.html
var page []byte
var buildVersion = "1.2.23"
var nativeLauncherB64 string // populated only by the signed release build
var home, base, library, legacyLibrary string
var httpClient = &http.Client{Timeout: 10 * time.Minute}
var allowed = map[string]bool{".mp4": true, ".m4v": true, ".mov": true, ".mkv": true, ".avi": true, ".webm": true, ".mpg": true, ".mpeg": true, ".ts": true, ".srt": true, ".ass": true, ".ssa": true, ".vtt": true}
var video = map[string]bool{".mp4": true, ".m4v": true, ".mov": true, ".mkv": true, ".avi": true, ".webm": true, ".mpg": true, ".mpeg": true, ".ts": true}

type Settings struct {
	Folder   string `json:"folder"`
	Chat     string `json:"chat"`
	Token    string `json:"token,omitempty"`
	Interval int    `json:"interval"`
	Auto     bool   `json:"auto"`
}
type Delivery struct {
	Path     string `json:"path"`
	ID       string `json:"id"`
	Hash     string `json:"hash"`
	Size     int64  `json:"size"`
	At       string `json:"at"`
	Notified bool   `json:"notified"`
}
type Progress struct {
	Position float64 `json:"position"`
	Duration float64 `json:"duration"`
	Updated  int64   `json:"updated"`
	Done     bool    `json:"done"`
	Resume bool `json:"resume,omitempty"`
	CheckpointAt int64 `json:"checkpointAt,omitempty"`
}
type RemoteFile struct {
	Path   string
	ID     string
	Size   int64
	Hashes map[string]string
}
type Status struct {
	State   string `json:"state"`
	Message string `json:"message"`
	File    string `json:"file"`
	Current int    `json:"current"`
	Total   int    `json:"total"`
	Last    string `json:"last"`
	Percent int    `json:"percent"`
	Updated int64 `json:"updated,omitempty"`
}

func initPaths() {
	home, _ = os.UserHomeDir()
	base = filepath.Join(home, "Library", "Application Support", "Family Hub")
	legacyLibrary = filepath.Join(home, "Movies", "Family Hub")
	library = filepath.Join(home, "Downloads", "Фильмы")
	if p := os.Getenv("FH_TEST_HOME"); p != "" {
		base = filepath.Join(p, "data")
		library = filepath.Join(p, "movies")
		legacyLibrary = filepath.Join(p, "legacy-movies")
	}
	os.MkdirAll(base, 0700)
	os.MkdirAll(library, 0755)
}
func read(name string, v any) error {
	b, e := os.ReadFile(filepath.Join(base, name))
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func write(name string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(base, ".tmp-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), filepath.Join(base, name))
}
func lock(name string, nonblock bool) (func(), error) {
	f, e := os.OpenFile(filepath.Join(base, name+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	m := syscall.LOCK_EX
	if nonblock {
		m |= syscall.LOCK_NB
	}
	if e = syscall.Flock(int(f.Fd()), m); e != nil {
		f.Close()
		return nil, e
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
func config() Settings {
	s := Settings{Interval: 300}
	read("settings.json", &s)
	if s.Interval < 60 {
		s.Interval = 300
	}
	return s
}
func stat(s Status) { s.Last = time.Now().Format("02.01.2006 15:04"); s.Updated=time.Now().Unix(); _=write("status.json",s) }
func fileExists(p string) bool { f, e := os.Stat(p); return e == nil && !f.IsDir() }
func rclone() string           { return filepath.Join(base, "bin", "rclone") }
func conf() string             { return filepath.Join(base, "rclone.conf") }
func cmd(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, rclone(), append([]string{"--config", conf()}, args...)...)
}
func getHTTP(u string, limit int64) ([]byte, error) {
	resp, e := httpClient.Get(u)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, errors.New("Слишком большой ответ")
	}
	return b, e
}
func installRclone() error {
	if fileExists(rclone()) {
		return nil
	}
	arch := "amd64"
	if runtime.GOARCH == "arm64" {
		arch = "arm64"
	}
	version := "v1.76.0"
	name := "rclone-" + version + "-osx-" + arch + ".zip"
	root := "https://downloads.rclone.org/" + version + "/"
	sums, e := getHTTP(root+"SHA256SUMS", 1<<20)
	if e != nil {
		return e
	}
	want := ""
	for _, line := range strings.Split(string(sums), "\n") {
		p := strings.Fields(line)
		if len(p) == 2 && strings.TrimPrefix(p[1], "*") == name {
			want = p[0]
		}
	}
	if len(want) != 64 {
		return errors.New("Контрольная сумма Rclone не найдена")
	}
	b, e := getHTTP(root+name, 100<<20)
	if e != nil {
		return e
	}
	h := sha256.Sum256(b)
	if !strings.EqualFold(hex.EncodeToString(h[:]), want) {
		return errors.New("Контрольная сумма Rclone не совпадает")
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		return e
	}
	for _, f := range z.File {
		if filepath.Base(f.Name) != "rclone" || f.FileInfo().IsDir() {
			continue
		}
		r, e := f.Open()
		if e != nil {
			return e
		}
		defer r.Close()
		os.MkdirAll(filepath.Dir(rclone()), 0700)
		tmp, e := os.CreateTemp(filepath.Dir(rclone()), ".rclone-")
		if e != nil {
			return e
		}
		defer os.Remove(tmp.Name())
		_, e = io.Copy(tmp, r)
		ce := tmp.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if e = os.Chmod(tmp.Name(), 0700); e != nil {
			return e
		}
		return os.Rename(tmp.Name(), rclone())
	}
	return errors.New("Исполняемый файл Rclone отсутствует")
}

var folderRE = regexp.MustCompile(`^[A-Za-z0-9_-]{10,150}$`)

func folderID(s string) (string, error) {
	s = strings.TrimSpace(s)
	if folderRE.MatchString(s) {
		return s, nil
	}
	u, e := url.Parse(s)
	if e == nil && u.Scheme == "https" && u.Hostname() == "drive.google.com" {
		p := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i, x := range p {
			if x == "folders" && i+1 < len(p) && folderRE.MatchString(p[i+1]) {
				return p[i+1], nil
			}
		}
		if x := u.Query().Get("id"); folderRE.MatchString(x) {
			return x, nil
		}
	}
	return "", errors.New("Вставьте ссылку на папку Google Drive или её ID")
}
var oauthClientIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]+\.apps\.googleusercontent\.com$`)
var oauthClientSecretRE = regexp.MustCompile(`^[A-Za-z0-9_-]{8,512}$`)

func validateDriveOAuth(id, secret string) error {
	if len(id) > 512 || !oauthClientIDRE.MatchString(id) || !oauthClientSecretRE.MatchString(secret) {
		return errors.New("Введите Client ID и Client Secret собственного OAuth-клиента Google (Desktop app).")
	}
	return nil
}

func setup(s Settings, clientID, clientSecret string) error {
	if e := validateDriveOAuth(clientID, clientSecret); e != nil {
		return e
	}
	u, e := lock("worker", true)
	if e != nil {
		return errors.New("Дождитесь окончания текущей загрузки")
	}
	defer u()
	id, e := folderID(s.Folder)
	if e != nil {
		return e
	}
	s.Folder = id
	stat(Status{State: "setup", Message: "Подготовка Rclone…"})
	if e = installRclone(); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	stat(Status{State: "setup", Message: "Войдите в Google в открывшемся браузере"})
	tempConf := filepath.Join(base, "rclone-setup.conf")
	os.Remove(tempConf)
	defer os.Remove(tempConf)
	c := exec.CommandContext(ctx, rclone(), "--config", tempConf, "config", "create", "family", "drive", "scope", "drive.readonly", "root_folder_id", id, "client_id", clientID, "client_secret", clientSecret, "config_is_local", "true")
	c.Stdin = strings.NewReader("\n")
	// rclone output can include OAuth credentials; do not log it or expose it in the UI.
	out, e := c.CombinedOutput()
	if e != nil {
		if bytes.Contains(out, []byte("rate_limit_exceeded")) {
			return errors.New("Google ограничил частоту авторизации OAuth-клиента. Проверьте, что используете собственный Client ID, и повторите позже.")
		}
		if ctx.Err() != nil {
			return errors.New("Время авторизации истекло. Закройте вкладку Google и повторите подключение.")
		}
		return errors.New("Не удалось авторизовать Google Drive. Проверьте OAuth-клиент, доступ и вход в браузере.")
	}
	if e = os.Chmod(tempConf, 0600); e != nil {
		return e
	}
	check := exec.CommandContext(ctx, rclone(), "--config", tempConf, "lsjson", "family:", "--max-depth", "1")
	if e = check.Run(); e != nil {
		return errors.New("Не удалось прочитать папку. Проверьте права Google Drive.")
	}
	if e = os.Rename(tempConf, conf()); e != nil {
		return e
	}
	old := config()
	old.Folder = id
	if e = write("settings.json", old); e != nil {
		return e
	}
	stat(Status{State: "idle", Message: "Google Drive подключён. Можно скачать фильмы."})
	return nil
}
func safePath(rel string) (string, error) {
	if e := checkDirectoryRoot(library); e != nil { return "", e }
	if rel == "" || strings.ContainsRune(rel, 0) || filepath.IsAbs(rel) || strings.Contains(rel, "\\") {
		return "", errors.New("Недопустимый путь")
	}
	parts := strings.Split(rel, "/")
	p := library
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".familyhub-") {
			return "", errors.New("Недопустимый путь")
		}
		p = filepath.Join(p, part)
		if fi, e := os.Lstat(p); e == nil && fi.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("Символическая ссылка запрещена")
		}
	}
	return p, nil
}
func digest(p string) (string, error) {
	f, e := os.Open(p)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := md5.New()
	_, e = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), e
}
func hashOf(f RemoteFile) string {
	for k, v := range f.Hashes {
		if strings.EqualFold(k, "md5") {
			return strings.ToLower(v)
		}
	}
	return ""
}
func keyOf(f RemoteFile) string {
	return f.ID + "|" + f.Path + "|" + hashOf(f) + fmt.Sprint("|", f.Size)
}
func already(m map[string]Delivery, f RemoteFile) bool {
	if _, ok := m[keyOf(f)]; ok {
		return true
	}
	h := hashOf(f)
	for _, d := range m {
		if h != "" && h == d.Hash && f.Size == d.Size && (f.Path == d.Path || (f.ID != "" && f.ID == d.ID)) {
			return true
		}
	}
	return false
}
func space() uint64 {
	var st syscall.Statfs_t
	if syscall.Statfs(library, &st) != nil {
		return 0
	}
	return uint64(st.Bavail) * uint64(st.Bsize)
}
func notify(s Settings, msg string) error {
	if s.Token == "" || s.Chat == "" {
		return errors.New("Telegram не настроен")
	}
	if !regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`).MatchString(s.Token) || !regexp.MustCompile(`^-?[0-9]+$`).MatchString(s.Chat) {
		return errors.New("Проверьте токен и chat ID")
	}
	b, _ := json.Marshal(map[string]string{"chat_id": s.Chat, "text": msg})
	c := &http.Client{Timeout: 15 * time.Second}
	resp, e := c.Post("https://api.telegram.org/bot"+s.Token+"/sendMessage", "application/json", bytes.NewReader(b))
	if e != nil {
		return errors.New("Telegram недоступен")
	}
	defer resp.Body.Close()
	var v struct{ OK bool }
	json.NewDecoder(resp.Body).Decode(&v)
	if !v.OK {
		return errors.New("Telegram отклонил сообщение")
	}
	return nil
}
func flush(m map[string]Delivery, s Settings) {
	if s.Token == "" || s.Chat == "" {
		return
	}
	for k, d := range m {
		if d.Notified {
			continue
		}
		if notify(s, fmt.Sprintf("Hub: файл доставлен и проверен ✅\n%s\nРазмер: %.2f ГБ\nМожно удалить этот файл из Google Drive.", d.Path, float64(d.Size)/1e9)) != nil {
			return
		}
		d.Notified = true
		m[k] = d
		write("deliveries.json", m)
	}
}
var manualWorker bool
func worker() error {
	u, e := lock("worker", !manualWorker)
	if e != nil {
		return nil
	}
	defer u()
	stat(Status{State:"checking",Message:"Проверяем новые фильмы…"})
	migrationWarning := ""
	if e = migrateLegacyLibrary(); e != nil {
		// A conflict in the obsolete folder must not stop new deliveries.
		migrationWarning = " Старые фильмы не перенесены: "+e.Error()
	}
	s := config()
	filepath.WalkDir(library, func(p string, d os.DirEntry, e error) error {
		if e == nil && !d.IsDir() && strings.HasPrefix(d.Name(), ".familyhub-part-") {
			os.Remove(p)
		}
		return nil
	})
	if !fileExists(conf()) || !fileExists(rclone()) {
		return errors.New("Подключите Google Drive в настройках или проверьте установку Rclone")
	}
	ledger := map[string]Delivery{}
	if e = read("deliveries.json", &ledger); e != nil && !os.IsNotExist(e) {
		return errors.New("Журнал доставки повреждён; загрузка остановлена")
	}
	if ledger == nil {
		ledger = map[string]Delivery{}
	}
	stat(Status{State: "checking", Message: "Проверяем новые фильмы…"})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	var scanErr bytes.Buffer
	scan := cmd(ctx,"lsjson","family:","-R","--files-only","--hash","--drive-skip-gdocs","--contimeout","15s","--timeout","60s")
	scan.Stderr=&scanErr
	b,e:=scan.Output()
	if e!=nil { return driveFailure("Не удалось проверить Google Drive",scanErr.String()) }
	var files []RemoteFile
	if e = json.Unmarshal(b, &files); e != nil {
		return e
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	todo := []RemoteFile{}
	counts := map[string]int{}
	for _, f := range files {
		if allowed[strings.ToLower(filepath.Ext(f.Path))] && f.Size >= 0 {
			rel, er := localMediaRel(f.Path)
			if er != nil { continue }
			counts[rel]++
			if !already(ledger, f) {
				todo = append(todo, f)
			}
		}
	}
	failed := 0
	completed := 0
	firstFailure := ""
	noteFailure := func(message string){ failed++; if firstFailure=="" {firstFailure=message} }
	for i, f := range todo {
		rel, er := localMediaRel(f.Path)
		if er != nil || counts[rel] > 1 {
			noteFailure("Совпадающие или недопустимые имена: "+f.Path)
			continue
		}
		target, e := safePath(rel)
		if e != nil {
			failed++
			continue
		}
		h := hashOf(f)
		if h == "" {
			noteFailure("Google Drive не предоставил MD5 для "+f.Path)
			continue
		}
		if fileExists(target) {
			fi, _ := os.Stat(target)
			if fi == nil || fi.Size() != f.Size {
				noteFailure("Локальный файл с таким именем имеет другой размер: "+f.Path)
				continue
			}
			got, e := digest(target)
			if e != nil || got != h {
				noteFailure("Локальный файл отличается от Google Drive: "+f.Path)
				continue
			}
		} else {
			if space() < uint64(f.Size)+500*1024*1024 {
				return errors.New("Недостаточно места для: " + f.Path)
			}
			if e = os.MkdirAll(filepath.Dir(target), 0755); e != nil {
				failed++
				continue
			}
			tmp, e := os.CreateTemp(filepath.Dir(target), ".familyhub-part-")
			if e != nil {
				failed++
				continue
			}
			name := tmp.Name()
			tmp.Close()
			os.Remove(name)
			stat(Status{State: "downloading", Message: "Скачиваем фильмы", File: f.Path, Current: i + 1, Total: len(todo), Percent: 0})
			c := cmd(ctx, "copyto", "family:"+f.Path, name, "--checksum", "--inplace", "--transfers", "1", "--checkers", "2", "--retries", "3", "--low-level-retries", "5", "--multi-thread-streams", "0", "--contimeout", "15s", "--timeout", "60s")
			var copyErr bytes.Buffer
			c.Stderr=&copyErr
			if e = c.Start(); e != nil {
				os.Remove(name)
				noteFailure("Не удалось запустить загрузку: "+f.Path)
				continue
			}
			done := make(chan error, 1)
			go func() { done <- c.Wait() }()
			t := time.NewTicker(2 * time.Second)
			run := true
			for run {
				select {
				case e = <-done:
					run = false
				case <-t.C:
					if fi, er := os.Stat(name); er == nil && f.Size > 0 {
						pct := int(fi.Size() * 100 / f.Size)
						if pct > 99 {
							pct = 99
						}
						stat(Status{State: "downloading", Message: "Скачиваем фильмы", File: f.Path, Current: i + 1, Total: len(todo), Percent: pct})
					}
				}
			}
			t.Stop()
			if e != nil {
				os.Remove(name)
				noteFailure(driveFailure("Не удалось скачать "+f.Path,copyErr.String()).Error())
				continue
			}
			fi, er := os.Stat(name)
			if er != nil || fi.Size() != f.Size {
				os.Remove(name)
				failed++
				continue
			}
			got, er := digest(name)
			if er != nil || got != h {
				os.Remove(name)
				failed++
				continue
			}
			if _, er = os.Lstat(target); !os.IsNotExist(er) {
				os.Remove(name)
				failed++
				continue
			}
			if e = os.Link(name, target); e != nil {
				os.Remove(name)
				failed++
				continue
			}
			os.Remove(name)
		}
		ledger[keyOf(f)] = Delivery{Path: f.Path, ID: f.ID, Hash: h, Size: f.Size, At: time.Now().Format(time.RFC3339)}
		if e = write("deliveries.json", ledger); e != nil {
			return e
		}
		completed++
	}
	msg := fmt.Sprintf("Новых файлов: %d. Скачано: %d.", len(todo), completed)
	state := "idle"
	if failed > 0 {
		state = "error"
		msg += fmt.Sprintf(" Не удалось обработать: %d. %s", failed,firstFailure)
		if firstFailure=="" {msg+=" Проверьте место на диске и права доступа."}
	}
	stat(Status{State: state, Message: msg+migrationWarning,Current:completed,Total:len(todo),Percent:100})
	// Notification failures must not delay the scan or each file download.
	flush(ledger,s)
	return nil
}
func driveFailure(prefix,detail string) error {
	d:=strings.ToLower(detail)
	switch {
	case strings.Contains(d,"invalid_grant"),strings.Contains(d,"invalid_token"),strings.Contains(d,"unauthorized"),strings.Contains(d,"401"):
		return errors.New(prefix+": требуется повторная авторизация Google Drive.")
	case strings.Contains(d,"rate_limit"),strings.Contains(d,"ratelimit"),strings.Contains(d,"quota"),strings.Contains(d,"429"):
		return errors.New(prefix+": Google ограничил число запросов или превышена квота.")
	case strings.Contains(d,"403"),strings.Contains(d,"permission denied"),strings.Contains(d,"forbidden"):
		return errors.New(prefix+": проверьте доступ к общей папке Google Drive.")
	case strings.Contains(d,"timeout"),strings.Contains(d,"connection"),strings.Contains(d,"no such host"):
		return errors.New(prefix+": проверьте подключение к интернету.")
	default: return errors.New(prefix+". Проверьте интернет, доступ к папке и свободное место.")
	}
}
func requestDownload() error {
	if !fileExists(conf()) || !fileExists(rclone()) {return errors.New("Google Drive не подключён. Откройте настройки.")}
	var status Status
	_ = read("status.json",&status)
	u,e:=lock("worker",true)
	if e==nil {defer u()} else {
		if !errors.Is(e,syscall.EWOULDBLOCK) && !errors.Is(e,syscall.EAGAIN) {return e}
		// An active transfer already serves this request. A startup migration
		// or post-download notification may hold the lock without doing a scan;
		// queue a manual worker rather than silently dropping the click.
		if status.State=="checking" || status.State=="downloading" || status.State=="setup" {return nil}
	}
	if status.State=="queued" && time.Now().Unix()-status.Updated<15 {return nil}
	stat(Status{State:"queued",Message:"Запускаем проверку Google Drive…"})
	if e=launchDetached("worker-manual");e!=nil {stat(Status{State:"error",Message:"Не удалось запустить загрузку"});return e}
	return nil
}
func runWorker() {
	if e := worker(); e != nil {
		stat(Status{State: "error", Message: e.Error()})
	}
}
func xmlEsc(s string) string { var b bytes.Buffer; xml.EscapeText(&b, []byte(s)); return b.String() }
func appPath() string {
	exe, _ := os.Executable()
	p := filepath.Dir(filepath.Dir(filepath.Dir(exe)))
	return p
}
func agentPath() string {
	return filepath.Join(home, "Library", "LaunchAgents", "local.familyhub.worker.plist")
}
func autoSetup(on bool) error {
	if runtime.GOOS != "darwin" {
		return errors.New("Только для macOS")
	}
	path := agentPath()
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	exec.Command("/bin/launchctl", "bootout", domain, path).Run()
	if !on {
		os.Remove(path)
		s := config()
		s.Auto = false
		return write("settings.json", s)
	}
	app := appPath()
	exe := filepath.Join(app, "Contents", "MacOS", "familyhub-engine")
	if !fileExists(exe) || !strings.HasPrefix(app, "/Applications/") && !strings.HasPrefix(app, filepath.Join(home, "Applications")+"/") {
		return errors.New("Сначала перенесите Family Hub.app в папку Программы")
	}
	os.MkdirAll(filepath.Dir(path), 0755)
	pl := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>Label</key><string>local.familyhub.worker</string><key>ProgramArguments</key><array><string>%s</string><string>worker</string></array><key>RunAtLoad</key><true/><key>StartInterval</key><integer>300</integer><key>StandardErrorPath</key><string>%s</string><key>StandardOutPath</key><string>%s</string></dict></plist>`, xmlEsc(exe), xmlEsc(filepath.Join(base, "worker.log")), xmlEsc(filepath.Join(base, "worker.log")))
	if e := os.WriteFile(path, []byte(pl), 0600); e != nil {
		return e
	}
	if b, e := exec.Command("/bin/launchctl", "bootstrap", domain, path).CombinedOutput(); e != nil {
		return fmt.Errorf("Не удалось включить службу: %s", strings.TrimSpace(string(b)))
	}
	s := config()
	s.Auto = true
	return write("settings.json", s)
}
func launchDetached(args ...string) error {
	exe, _ := os.Executable()
	c := exec.Command(exe, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if e := c.Start(); e != nil {
		return e
	}
	return c.Process.Release()
}
func progressMap() map[string]Progress {
	m := map[string]Progress{}
	read("progress.json", &m)
	if m == nil {
		m = map[string]Progress{}
	}
	return m
}
func saveProgress(path string, p Progress) error {
	_,e := storeProgress(path,p,"progress",false)
	return e
}

// All progress mutations are serialized separately from the updater. The
// update service replaces the app bundle, not this application-support data.
func storeProgress(path string, p Progress, action string, on bool) (Progress,error) {
	u, e := lock("progress", false)
	if e != nil {
		return Progress{},e
	}
	defer u()
	m := map[string]Progress{}
	if e := read("progress.json",&m); e != nil && !os.IsNotExist(e) {
		return Progress{},fmt.Errorf("Не удалось прочитать историю просмотра: %w",e)
	}
	if m == nil { m = map[string]Progress{} }
	old := m[path]
	if action=="progress-checkpoint" {
		p,e=mergePlaybackCheckpoint(old,p,on)
		if e!=nil{return Progress{},e}
		if p==old{return old,nil}
		m[path]=p
		return p,writePlaybackHistory(m)
	}
	switch action {
	case "progress-mark":
		p = old
		p.Done = on
		p.Resume=false
		if on && p.Duration > 0 { p.Position = p.Duration }
		if !on { p.Position = 0 }
	case "progress-playback":
		if old.Done { p.Done = true }
		if p.Duration <= 0 { p.Duration = old.Duration }
	}
	if action == "progress" && p.Duration > 0 && p.Position >= p.Duration*0.95 {
		p.Done = true
	}
	if p.Duration > 0 && p.Position > p.Duration { p.Position = p.Duration }
	if action == "progress-playback" && p.Position == 0 && old.Position > 0 && !on {
		// Metadata resets must not erase a valid checkpoint. A deliberate
		// seek to zero is distinguished by the explicit On flag.
		p.Position = old.Position
	}
	p.Updated = time.Now().Unix()
	p.CheckpointAt=time.Now().UnixMilli()
	m[path] = p
	return p,writePlaybackHistory(m)
}

type Media struct {
	Path     string   `json:"path"`
	Title    string   `json:"title"`
	Group    string   `json:"group"`
	Season   string   `json:"season"`
	Size     int64    `json:"size"`
	Progress Progress `json:"progress"`
	Added    int64    `json:"added"`
}

func movies() []Media {
	_ = recoverPlaybackCheckpoint()
	m := progressMap()
	out := []Media{}
	if checkDirectoryRoot(library) != nil { return out }
	filepath.WalkDir(library, func(p string, d os.DirEntry, e error) error {
		if e != nil { return nil }
		if d.IsDir() {
			if p != library && strings.HasPrefix(d.Name(),".") { return filepath.SkipDir }
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() || !video[strings.ToLower(filepath.Ext(p))] { return nil }
		rel, _ := filepath.Rel(library, p)
		if strings.HasPrefix(d.Name(), ".familyhub-") {
			return nil
		}
		parts := strings.Split(rel, string(filepath.Separator))
		group := "Фильмы"
		season := ""
		if len(parts) >= 3 {
			group = parts[len(parts)-3]
			season = parts[len(parts)-2]
		}
		if len(parts) >= 4 {
			group = parts[len(parts)-3]
		}
		fi, e := d.Info()
		if e != nil {
			return nil
		}
		out = append(out, Media{rel, strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())), group, season, fi.Size(), m[rel], fi.ModTime().Unix()})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
// Read the actual on-disk folder tree, including empty folders. Never follow links.
func libraryFolders() []string {
	out := []string{}
	if checkDirectoryRoot(library) != nil { return out }
	_ = filepath.WalkDir(library,func(p string,d os.DirEntry,e error) error {
		if e != nil { return nil }
		if p == library { return nil }
		if !d.IsDir() { return nil }
		if strings.HasPrefix(d.Name(),".") { return filepath.SkipDir }
		rel,e := filepath.Rel(library,p)
		if e == nil { out = append(out,filepath.ToSlash(rel)) }
		return nil
	})
	sort.Strings(out)
	return out
}
func open(args ...string) error {
	c := exec.Command("/usr/bin/open", args...)
	if e := c.Start(); e != nil {
		return e
	}
	go c.Wait()
	return nil
}
func iinaBundle() string {
	for _, root := range []string{"/Applications", filepath.Join(home, "Applications")} {
		p := filepath.Join(root, "IINA.app")
		if fileExists(filepath.Join(p,"Contents","MacOS","IINA")) { return p }
	}
	return ""
}
func playerCLI() string {
	bundle := iinaBundle()
	if bundle == "" { return "" }
	p := filepath.Join(bundle, "Contents", "MacOS", "iina-cli")
	if fileExists(p) { return p }
	return ""
}
func iinaArgs(p, sock string, pr Progress) []string {
	args := []string{"--no-stdin", "--mpv-input-ipc-server="+sock, "--mpv-save-position-on-quit=yes"}
	if pr.Position > 0 && !pr.Done {
		args = append(args, fmt.Sprintf("--mpv-start=%.3f",pr.Position))
	}
	return append(args,p)
}
func playExternal(rel string) error {
	p, e := safePath(rel)
	if e != nil || !fileExists(p) || !video[strings.ToLower(filepath.Ext(p))] {
		return errors.New("Фильм не найден")
	}
	bundle := iinaBundle()
	if bundle == "" {
		return errors.New("Для MKV и других форматов установите IINA в настройках")
	}
	cli := playerCLI()
	if cli == "" { return open("-a",bundle,p) }
	externalRelease,e := lock("external-playback",true)
	if e != nil { return errors.New("IINA уже воспроизводит фильм") }
	defer externalRelease()
	dir, e := os.MkdirTemp("", "fhp-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "p.sock")
	pr := progressMap()[rel]
	args := iinaArgs(p,sock,pr)
	c := exec.Command(cli,args...)
	if e = c.Start(); e != nil {
		return open("-a",bundle,p)
	}
	exit := make(chan error,1)
	go func(){ exit <- c.Wait() }()
	var conn net.Conn
	for i := 0; i < 60; i++ {
		select {
		case cliErr := <-exit:
			if cliErr != nil { return open("-a",bundle,p) }
		default:
		}
		conn, e = net.DialTimeout("unix", sock, 300*time.Millisecond)
		if e == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if conn == nil {
		return errors.New("IINA запущен, но автоматический прогресс недоступен")
	}
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	go func() {
		for _, prop := range []string{"time-pos", "duration", "eof-reached", "path"} {
			b, _ := json.Marshal(map[string]any{"command": []any{"observe_property", 1, prop}})
			conn.Write(append(b, '\n'))
		}
	}()
	last := time.Now()
	playing := true
	for scanner.Scan() {
		var v struct {
			Event  string
			Name   string
			Data   json.RawMessage
			Reason string
		}
		if json.Unmarshal(scanner.Bytes(), &v) != nil {
			continue
		}
		if v.Event == "end-file" && v.Reason == "eof" {
			pr.Done = true
			pr.Position = pr.Duration
			saveProgress(rel, pr)
			break
		}
		switch v.Name {
		case "path":
			var val string
			if json.Unmarshal(v.Data, &val) == nil && val != "" {
				playing = val == p
			}
		case "time-pos":
			var val float64
			if playing && string(v.Data) != "null" && json.Unmarshal(v.Data, &val) == nil {
				pr.Position = val
			}
		case "duration":
			var val float64
			if playing && json.Unmarshal(v.Data, &val) == nil && val > 0 {
				pr.Duration = val
			}
		case "eof-reached":
			var val bool
			if playing && json.Unmarshal(v.Data, &val) == nil && val {
				pr.Done = true
			}
		}
		if playing && time.Since(last) > 4*time.Second {
			saveProgress(rel, pr)
			last = time.Now()
		}
		if !playing {
			break
		}
	}
	if pr.Duration > 0 {
		saveProgress(rel, pr)
	}
	return nil
}
func jsonOut(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}
func result(w http.ResponseWriter, e error) {
	if e != nil {
		jsonOut(w, map[string]any{"ok": false, "message": e.Error()})
	} else {
		jsonOut(w, map[string]any{"ok": true})
	}
}
func appInstalled(name string) bool {
	for _, p := range []string{filepath.Join("/Applications", name+".app"), filepath.Join(home, "Applications", name+".app")} {
		if i, e := os.Stat(p); e == nil && i.IsDir() {
			return true
		}
	}
	return false
}
func statusNow() Status {
	s := Status{State: "idle", Message: "Готово к работе"}
	read("status.json", &s)
	if s.State == "queued" && time.Now().Unix()-s.Updated>15 {
		if u,e:=lock("worker",true);e==nil {u();s.State="error";s.Message="Не удалось запустить проверку. Нажмите «Скачать фильмы» ещё раз."}
	}
	if s.State == "downloading" || s.State == "checking" || s.State == "setup" {
		if u, e := lock("worker", true); e == nil {
			u()
			s.State = "error"
			s.Message = "Предыдущая задача остановилась. Нажмите «Скачать фильмы»."
		}
	}
	return s
}
func serve() (string, func(), error) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return "", nil, e
	}
	buf := make([]byte, 24)
	rand.Read(buf)
	prefix := "/" + hex.EncodeToString(buf) + "/"
	host := l.Addr().String()
	var mutex sync.Mutex
	// The built-in player holds this lock for its whole session. The updater
	// acquires the same lock before replacing the application.
	var playbackUnlock func()
	var playbackMu sync.Mutex
	usb := &usbManager{}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; media-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		route := strings.TrimPrefix(r.URL.Path, prefix)
		if route == "" && r.Method == "GET" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(bytes.ReplaceAll(page, []byte("__HUB_VERSION__"), []byte(buildVersion)))
			return
		}
		if route == "api/state" && r.Method == "GET" {
			s := config()
			s.Token = ""
			jsonOut(w, map[string]any{"settings": s, "connected": fileExists(conf()), "status": statusNow(), "movies": movies(), "folders": libraryFolders(), "free": space(), "iina": iinaBundle() != "", "rustdesk": appInstalled("RustDesk"), "telegram": appInstalled("Telegram") || appInstalled("Telegram Desktop"), "agent": fileExists(agentPath()), "updateStatus": updateStatusText(), "updateFast": fastUpdateMode(), "signingStatus": stableSigningStatus(), "fnStatus": fnKeyboardStatus(), "directKeysStatus": directKeysStatus(), "fnEnabled": !fileExists(fnDisabled())})
			return
		}
		if route == "api/usb-volumes" && r.Method == "GET" {
			volumes,e:=usbVolumes()
			if e!=nil{result(w,e);return}
			jsonOut(w,map[string]any{"ok":true,"volumes":volumes})
			return
		}
		if route == "api/usb-status" && r.Method == "GET" {
			jsonOut(w,map[string]any{"ok":true,"status":usb.snapshot()})
			return
		}
		if route == "api/usb-contents" && r.Method == "GET" {
			v,e:=usbFind(r.URL.Query().Get("key"))
			if e!=nil{result(w,e);return}
			entries,truncated,e:=usbEntries(v)
			if e!=nil{result(w,e);return}
			jsonOut(w,map[string]any{"ok":true,"entries":entries,"truncated":truncated})
			return
		}
		if route == "api/cinema-request" && r.Method == "GET" {
			jsonOut(w,map[string]any{"open":consumeCinemaRequest()})
			return
		}
		if route == "api/desktop" && r.Method == "GET" {
			apps, e := desktopApps()
			if e != nil { jsonOut(w, map[string]any{"ok":false,"message":e.Error()}); return }
			jsonOut(w, map[string]any{"ok":true,"apps":apps})
			return
		}
		if route == "api/progress" && r.Method == "GET" {
			rel := r.URL.Query().Get("path")
			p,e := safePath(rel)
			if e != nil || !fileExists(p) || !video[strings.ToLower(filepath.Ext(p))] {
				result(w,errors.New("Фильм не найден")); return
			}
			if e=recoverPlaybackCheckpoint();e!=nil{result(w,e);return}
			m := map[string]Progress{}
			if e = read("progress.json",&m); e != nil && !os.IsNotExist(e) {
				result(w,errors.New("Не удалось прочитать историю просмотра")); return
			}
			jsonOut(w,map[string]any{"ok":true,"progress":m[rel]})
			return
		}
		if route == "thumbnail" && r.Method == "GET" {
			serveThumbnail(w,r)
			return
		}
		if route == "media" && r.Method == "GET" {
			p, e := safePath(r.URL.Query().Get("path"))
			if e != nil || !video[strings.ToLower(filepath.Ext(p))] {
				http.NotFound(w, r)
				return
			}
			http.ServeFile(w, r, p)
			return
		}
		if r.Method != "POST" || r.Header.Get("X-Family-Hub") != "1" {
			http.Error(w, "Forbidden", 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var data struct {
			Action   string
			Path     string
			Paths []string
			Folder   string
			Token    string
			Chat     string
			ClientID string
			ClientSecret string
			Progress Progress
			On       bool
		}
		if e := json.NewDecoder(r.Body).Decode(&data); e != nil {
			result(w, e)
			return
		}
		if route != "api/action" {
			http.NotFound(w, r)
			return
		}
		// Progress survives app-bundle replacement. Do not lose a mark or a
		// playback checkpoint when the updater briefly holds update-apply.
		if data.Action == "progress" || data.Action == "progress-playback" || data.Action == "progress-mark" || data.Action == "progress-checkpoint" {
			p,e := safePath(data.Path)
			if e != nil || !fileExists(p) || !video[strings.ToLower(filepath.Ext(p))] || data.Progress.Position < 0 || data.Progress.Duration < 0 {
				result(w,errors.New("Некорректный файл или прогресс"))
				return
			}
			saved,e := storeProgress(data.Path,data.Progress,data.Action,data.On)
			if e != nil { result(w,e);return }
			jsonOut(w,map[string]any{"ok":true,"progress":saved})
			return
		}
		// Releasing a playback lock must never be blocked by the updater:
		// that would leave the updater and the cinema waiting on one another.
		if data.Action == "playback-state" && !data.On {
			playbackMu.Lock()
			if playbackUnlock != nil { playbackUnlock(); playbackUnlock = nil }
			playbackMu.Unlock()
			result(w,nil)
			return
		}
		// Other actions are excluded while an update is being installed.
		unlockUpdate, err := lock("update-apply", true)
		if err != nil {
			result(w, errors.New("Устанавливается обновление Hub"))
			return
		}
		defer unlockUpdate()
		if data.Action != "update-idle" {
			os.Remove(filepath.Join(base, "ui-idle.json"))
		}
		switch data.Action {
		case "playback-state":
			playbackMu.Lock()
			defer playbackMu.Unlock()
			if data.On && playbackUnlock == nil {
				playbackUnlock, err = lock("playback", true)
				if err != nil {
					result(w, errors.New("Не удалось открыть плеер: устанавливается обновление"))
					return
				}
			} else if !data.On && playbackUnlock != nil {
				playbackUnlock()
				playbackUnlock = nil
			}
			result(w, nil)
		case "update-idle":
			if !data.On {
				os.Remove(filepath.Join(base, "ui-idle.json"))
				result(w, nil)
				return
			}
			result(w, write("ui-idle.json", map[string]any{"pid": os.Getpid(), "parent": os.Getppid(), "at": time.Now().Unix()}))
		case "update-mode":
			if !fileExists(filepath.Join(base, "updater", "hub-updater")) {
				result(w, errors.New("Механизм обновлений пока не установлен"))
				return
			}
			marker := filepath.Join(base, "updater", "fast-check")
			var e error
			if data.On {
				e = os.WriteFile(marker, []byte("1"), 0600)
			} else {
				e = os.Remove(marker)
				if os.IsNotExist(e) {
					e = nil
				}
			}
			if e == nil {
				e = os.WriteFile(filepath.Join(base, "updater", "check-now"), []byte("1"), 0600)
			}
			result(w, e)
			if e == nil {
				go exec.Command("/bin/launchctl", "kickstart", fmt.Sprintf("gui/%d/local.hub.updater", os.Getuid())).Run()
			}
		case "check-update":
			if !fileExists(filepath.Join(base, "updater", "hub-updater")) {
				result(w, errors.New("Механизм обновлений пока не установлен"))
				return
			}
			result(w, os.WriteFile(filepath.Join(base, "updater", "check-now"), []byte("1"), 0600))
			go exec.Command("/bin/launchctl", "kickstart", fmt.Sprintf("gui/%d/local.hub.updater", os.Getuid())).Run()
		case "drive-console":
			result(w, open("https://console.cloud.google.com/auth/clients"))
		case "setup":
			data.ClientID = strings.TrimSpace(data.ClientID)
			data.ClientSecret = strings.TrimSpace(data.ClientSecret)
			if e := validateDriveOAuth(data.ClientID, data.ClientSecret); e != nil {
				result(w, e)
				return
			}
			if _, e := folderID(data.Folder); e != nil {
				result(w, e)
				return
			}
			if !mutex.TryLock() {
				result(w, errors.New("Настройка уже идёт"))
				return
			}
			go func() {
				defer mutex.Unlock()
				if e := setup(Settings{Folder: data.Folder}, data.ClientID, data.ClientSecret); e != nil {
					stat(Status{State: "error", Message: e.Error()})
				}
			}()
			result(w, nil)
		case "usb-copy","usb-eject":
			result(w,usb.start(data.Path,data.Paths,data.Action=="usb-eject"))
		case "download":
			result(w, requestDownload())
		case "settings":
			s := config()
			if data.Chat != "" && !regexp.MustCompile(`^-?[0-9]+$`).MatchString(data.Chat) {
				result(w, errors.New("Некорректный chat ID"))
				return
			}
			if data.Token != "" && !regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`).MatchString(data.Token) {
				result(w, errors.New("Некорректный токен бота"))
				return
			}
			s.Chat = data.Chat
			if data.Token != "" {
				s.Token = data.Token
			}
			result(w, write("settings.json", s))
		case "test":
			result(w, notify(config(), "Hub: тест уведомлений. Всё подключено."))
		case "auto":
			result(w, autoSetup(data.On))
		case "restart", "shutdown":
			if usb.busy(){result(w,errors.New("Дождитесь безопасного извлечения флешки"));return}
			if runtime.GOOS != "darwin" {
				result(w, errors.New("Только macOS"))
				return
			}
			// System Events may request Automation permission; no sudo or forced shutdown.
			script := `tell application "System Events" to shut down`
			if data.Action == "restart" {
				script = `tell application "System Events" to restart`
			}
			out, err := exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput()
			if err != nil {
				result(w, fmt.Errorf("Не удалось выполнить команду питания: %s", strings.TrimSpace(string(out))))
				return
			}
			result(w, nil)
		case "fn-keyboard":
			result(w,toggleFnKeyboard(data.On))
		case "direct-keys-repair":
			result(w,ensureDirectKeys())
		case "function-key-settings":
			result(w,openFunctionKeySettings())
		case "fn-repair":
			result(w,repairFnKeyboard())
		case "fn-permission":
			result(w,fnPrivacySettings())
		case "fn-reveal":
			result(w,exec.Command("/usr/bin/open","-R",fnBundle()).Run())
		case "mac-settings":
			result(w,exec.Command("/usr/bin/open","-b","com.apple.systempreferences").Run())
		case "keychain-access":
			result(w,exec.Command("/usr/bin/open","-b","com.apple.keychainaccess").Run())
		case "stable-signing":
			result(w,requestStableSigning())
		case "browser":
			result(w, open("-a","Safari"))
		case "youtube":
			result(w, open("-a","Safari","https://www.youtube.com/"))
		case "app-control":
			result(w, desktopControl(data.Path,data.On))
		case "close-apps":
			_, e := desktopHelper("quit","all")
			result(w,e)
		case "empty-trash":
			if !data.On { result(w,errors.New("Подтвердите очистку корзины")); return }
			result(w,emptySystemTrash())
		case "telegram":
			if appInstalled("Telegram") {
				result(w, open("-a", "Telegram"))
			} else if appInstalled("Telegram Desktop") {
				result(w, open("-a", "Telegram Desktop"))
			} else {
				result(w, open("https://web.telegram.org/"))
			}
		case "help":
			if !appInstalled("RustDesk") {
				result(w, errors.New("Установите и настройте RustDesk один раз"))
				return
			}
			e := open("-a", "RustDesk")
			if e == nil && config().Token != "" {
				e = notify(config(), "Hub: родители запросили помощь. Открой RustDesk и подключись по сохранённому ID после подтверждения.")
			}
			result(w, e)
		case "install-rustdesk":
			result(w, open("https://rustdesk.com/download"))
		case "install-iina":
			result(w, open("https://iina.io/download/"))
		case "folder":
			result(w, open(library))
		case "login-items":
			result(w, open("x-apple.systempreferences:com.apple.preference.users"))
		case "external":
			if iinaBundle() == "" {
				result(w, errors.New("Сначала установите IINA"))
				return
			}
			p, e := safePath(data.Path)
			if e != nil || !fileExists(p) {
				result(w, errors.New("Файл не найден"))
				return
			}
			result(w, launchDetached("play", data.Path))
		case "trash", "trash-many", "trash-folder":
			if !data.On { result(w,errors.New("Подтвердите перемещение в корзину")); return }
			paths := data.Paths
			if data.Action == "trash" || data.Action == "trash-folder" { paths = []string{data.Path} }
			if len(paths) == 0 || len(paths) > 200 { result(w,errors.New("Выберите от 1 до 200 фильмов")); return }
			workerRelease,e := lock("worker",true)
			if e != nil { result(w,errors.New("Дождитесь окончания загрузки")); return }
			defer workerRelease()
			playRelease,e := lock("playback",true)
			if e != nil { result(w,errors.New("Закройте видеоплеер")); return }
			defer playRelease()
			externalRelease,e := lock("external-playback",true)
			if e != nil { result(w,errors.New("Закройте IINA")); return }
			defer externalRelease()
			if data.Action == "trash-folder" {
				result(w,trashMediaFolder(data.Path))
				return
			}
			seen := map[string]bool{}
			for _,p := range paths {
				if seen[p] { continue }
				seen[p] = true
				target,e := safePath(p)
				if e != nil || !fileExists(target) || !video[strings.ToLower(filepath.Ext(p))] { result(w,errors.New("Фильм не найден")); return }
			}
			for p := range seen {
				if e = trashMedia(p); e != nil { result(w,e); return }
			}
			result(w,nil)
		default:
			result(w, errors.New("Неизвестная команда"))
		}
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(l)
	return "http://" + host + prefix, func() { server.Close() }, nil
}
func fastUpdateMode() bool {
	b, _ := os.ReadFile(filepath.Join(base, "updater", "fast-check"))
	return strings.TrimSpace(string(b)) == "1"
}

func updateStatusText() string {
	b, e := os.ReadFile(filepath.Join(base, "updater", "status.txt"))
	if e != nil {
		return "Ожидается первая проверка обновлений."
	}
	return strings.TrimSpace(string(b))
}
func main() {
	if len(os.Args) == 2 && os.Args[1] == "--native-launcher" {
		if nativeLauncherB64 == "" { os.Exit(1) }
		fmt.Print(nativeLauncherB64)
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(buildVersion)
		return
	}
	initPaths()
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "direct-keys":
			_ = applyDirectKeys()
			return
		case "worker", "worker-manual":
			if args[0]=="worker-manual" { manualWorker=true }
			runWorker()
			return
		case "play":
			if len(args) > 1 {
				if e := playExternal(args[1]); e != nil {
					fmt.Fprintln(os.Stderr, e)
				}
			}
			return
		case "gui":
			if len(args) > 1 {
				os.Remove(filepath.Join(base, "ui-idle.json"))
				u, close, e := serve()
				if e != nil {
					return
				}
				defer close()
				os.WriteFile(args[1], []byte(u), 0600)
				go func(){_ = recoverPlaybackCheckpoint(); migrateAtStartup()}()
				go ensureQuietUpdater()
				go configureFnKeyboardAtStartup()
				go configureDirectKeys()
				select {}
			}
			return
		case "preview":
			migrateAtStartup()
			u, _, e := serve()
			if e != nil {
				panic(e)
			}
			fmt.Println(u)
			select {}
		}
	}
	u, close, e := serve()
	if e != nil {
		return
	}
	defer close()
	if runtime.GOOS == "darwin" {
		exe, _ := os.Executable()
		script := filepath.Join(filepath.Dir(filepath.Dir(exe)), "Resources", "window.js")
		c := exec.Command("/usr/bin/osascript", "-l", "JavaScript", script, u)
		start := time.Now()
		err := c.Run()
		if err != nil && time.Since(start) < 10*time.Second {
			open(u)
			time.Sleep(24 * time.Hour)
		}
		return
	}
	fmt.Println(u)
	select {}
}
