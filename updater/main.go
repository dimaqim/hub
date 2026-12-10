// Hub updater: only signed, versioned engine releases from the configured repository.
package main

import (
	"bytes"
	"debug/macho"
	"encoding/base64"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const app = "/Applications/Family Hub.app"
const engine = app + "/Contents/MacOS/familyhub-engine"
const wrapper = app + "/Contents/MacOS/FamilyHub"
const plist = app + "/Contents/Info.plist"
const normalCheckInterval = 20 * time.Minute
const fastCheckInterval = 10 * time.Second
const nativeEditVersion = 1002008
const nativeEditMarker = "Contents/Resources/HubNativeEdit-v1"

func needsNativeRepair(cur int64) bool {
	if cur < nativeEditVersion { return false }
	_, e := os.Stat(filepath.Join(app, nativeEditMarker))
	return e != nil || needsSigningRepair()
}

func shouldInstall(v, cur int64, repair bool) bool {
	return v > cur || (v == cur && repair && v >= nativeEditVersion)
}

func decodeNativeLauncher(encoded string) ([]byte, error) {
	if len(encoded) > 4<<20 { return nil, errors.New("native launcher too large") }
	b, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil { return nil, e }
	f, e := macho.NewFile(bytes.NewReader(b))
	if e != nil { return nil, e }
	defer f.Close()
	if f.Cpu != macho.CpuAmd64 || f.Type != macho.TypeExec {
		return nil, errors.New("native launcher is not an Intel macOS executable")
	}
	return b, nil
}

func checkInterval(fast bool) time.Duration {
	if fast {
		return fastCheckInterval
	}
	return normalCheckInterval
}

var home, base, dir string
var client = &http.Client{Timeout: 5 * time.Minute}
var verRE = regexp.MustCompile(`^([0-9]{1,4})\.([0-9]{1,3})\.([0-9]{1,3})$`)
var repoRE = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$`)

type Manifest struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}
type Idle struct {
	Pid    int   `json:"pid"`
	Parent int   `json:"parent"`
	At     int64 `json:"at"`
}

func version(s string) (int64, error) {
	m := verRE.FindStringSubmatch(s)
	if m == nil {
		return 0, errors.New("invalid version")
	}
	a, _ := strconv.ParseInt(m[1], 10, 64)
	b, _ := strconv.ParseInt(m[2], 10, 64)
	c, _ := strconv.ParseInt(m[3], 10, 64)
	return a*1000000 + b*1000 + c, nil
}
func verify(pub, body, sig []byte) (Manifest, error) {
	var m Manifest
	p, _ := pem.Decode(pub)
	if p == nil {
		return m, errors.New("invalid key")
	}
	k, e := x509.ParsePKIXPublicKey(p.Bytes)
	if e != nil {
		return m, e
	}
	r, ok := k.(*rsa.PublicKey)
	if !ok || r.N.BitLen() < 2048 {
		return m, errors.New("invalid RSA key")
	}
	h := sha256.Sum256(body)
	if e = rsa.VerifyPKCS1v15(r, crypto.SHA256, h[:], sig); e != nil {
		return m, e
	}
	if e = json.Unmarshal(body, &m); e != nil {
		return m, e
	}
	if _, e = version(m.Version); e != nil {
		return m, e
	}
	b, e := hex.DecodeString(m.SHA256)
	if e != nil || len(b) != 32 || m.Size < 1 || m.Size > 100*1024*1024 {
		return m, errors.New("invalid manifest")
	}
	return m, nil
}
func fileHash(path string) (string, int64, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, e
}
func verifiedFile(path string, m Manifest) error {
	h, n, e := fileHash(path)
	if e != nil {
		return e
	}
	if h != m.SHA256 || n != m.Size {
		return errors.New("hash/size mismatch")
	}
	return nil
}
func get(url string, max int64) ([]byte, error) {
	r, e := client.Get(url)
	if e != nil {
		return nil, e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", r.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, max+1))
	if int64(len(b)) > max {
		return nil, errors.New("asset too large")
	}
	return b, e
}
func atomic(path string, b []byte, mode os.FileMode) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".hub-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if e = f.Chmod(mode); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), path)
}
func read(name string) []byte { b, _ := os.ReadFile(filepath.Join(dir, name)); return b }
func status(s string)         { fmt.Println(s); atomic(filepath.Join(dir, "status.txt"), []byte(s+"\n"), 0600) }
func cmd(name string, args ...string) error {
	b, e := exec.Command(name, args...).CombinedOutput()
	if e != nil {
		return fmt.Errorf("%s: %w: %s", name, e, strings.TrimSpace(string(b)))
	}
	return nil
}
func out(name string, args ...string) string {
	b, _ := exec.Command(name, args...).Output()
	return strings.TrimSpace(string(b))
}
func lock(path string) (func(), error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, e
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}
func installed() (string, error) {
	v := out("/usr/libexec/PlistBuddy", "-c", "Print :CFBundleShortVersionString", plist)
	_, e := version(v)
	return v, e
}
func pending() (Manifest, error) {
	m, e := verify(read("public.pem"), read("pending.json"), read("pending.sig"))
	if e != nil {
		return m, e
	}
	return m, verifiedFile(filepath.Join(dir, "pending-engine"), m)
}
func clearPending() {
	for _, n := range []string{"pending.json", "pending.sig", "pending-engine"} {
		os.Remove(filepath.Join(dir, n))
	}
}
func check(repo string, cur int64) error {
	root := "https://github.com/" + repo + "/releases/"
	body, e := get(root+"latest/download/hub-manifest.json", 8192)
	if e != nil {
		return e
	}
	sig, e := get(root+"latest/download/hub-manifest.sig", 8192)
	if e != nil {
		return e
	}
	m, e := verify(read("public.pem"), body, sig)
	if e != nil {
		return e
	}
	v, _ := version(m.Version)
	if !shouldInstall(v, cur, needsNativeRepair(cur)) {
		status("Hub обновлён. Последняя проверка: " + time.Now().Format("02.01 15:04"))
		return nil
	}
	if old, e := pending(); e == nil {
		ov, _ := version(old.Version)
		if ov >= v {
			return nil
		}
	}
	bin, e := get(root+"download/v"+m.Version+"/familyhub-engine", m.Size)
	if e != nil {
		return e
	}
	h := sha256.Sum256(bin)
	if int64(len(bin)) != m.Size || hex.EncodeToString(h[:]) != m.SHA256 {
		return errors.New("download hash mismatch")
	}
	if e = atomic(filepath.Join(dir, "pending-engine"), bin, 0700); e != nil {
		return e
	}
	if e = atomic(filepath.Join(dir, "pending.sig"), sig, 0600); e != nil {
		return e
	}
	if e = atomic(filepath.Join(dir, "pending.json"), body, 0600); e != nil {
		return e
	}
	status("Обновление " + m.Version + " загружено. Подготовка установки…")
	return nil
}
func pids(pattern string) []int {
	var p []int
	for _, s := range strings.Fields(out("/usr/bin/pgrep", "-f", pattern)) {
		if n, e := strconv.Atoi(s); e == nil && n > 1 && n != os.Getpid() {
			p = append(p, n)
		}
	}
	return p
}
func contains(p []int, n int) bool {
	for _, v := range p {
		if v == n {
			return true
		}
	}
	return false
}

const wp = `^/Applications/Family Hub[.]app/Contents/MacOS/FamilyHub( |$)`
const ep = `^/Applications/Family Hub[.]app/Contents/MacOS/familyhub-engine( |$)`
const gp = `^/Applications/Family Hub[.]app/Contents/MacOS/familyhub-engine gui( |$)`

func waitGone(pattern string) bool {
	for i := 0; i < 30; i++ {
		if len(pids(pattern)) == 0 {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}
func closeIdle(fast bool) (bool, error) {
	w, g, all := pids(wp), pids(gp), pids(ep)
	if len(w) == 0 && len(all) == 0 {
		return false, nil
	}
	if len(w) != 1 || len(g) != 1 || len(all) != 1 {
		return false, errors.New("Hub выполняет задачу")
	}
	// Fast mode is explicitly enabled by the owner: do not wait for a UI idle heartbeat.
	// Installation already holds worker and playback locks. Verify the GUI process
	// belongs to this exact launcher before signalling either process.
	if !fast {
		var idle Idle
		b, _ := os.ReadFile(filepath.Join(base, "ui-idle.json"))
		if json.Unmarshal(b, &idle) != nil || idle.Pid != g[0] || idle.Parent != w[0] || time.Now().Unix()-idle.At > 40 || time.Now().Unix()-idle.At < 0 {
			return false, errors.New("откройте главный экран; обычный режим ждёт простоя")
		}
	}
	if out("/bin/ps", "-o", "ppid=", "-p", strconv.Itoa(g[0])) != strconv.Itoa(w[0]) ||
		!contains(pids(wp), w[0]) || !contains(pids(gp), g[0]) {
		return false, errors.New("процессы изменились")
	}
	if e := syscall.Kill(w[0], syscall.SIGTERM); e != nil {
		return false, e
	}
	if contains(pids(gp), g[0]) {
		_ = syscall.Kill(g[0], syscall.SIGTERM)
	}
	if !waitGone(wp) || !waitGone(ep) {
		return true, errors.New("Hub ещё закрывается")
	}
	return true, nil
}
func setPlist(path, key, val string) error {
	if e := cmd("/usr/libexec/PlistBuddy", "-c", "Set :"+key+" "+val, path); e != nil {
		return cmd("/usr/libexec/PlistBuddy", "-c", "Add :"+key+" string "+val, path)
	}
	return nil
}
func recoverSwap() error {
	work := strings.TrimSpace(string(read("swap-path")))
	if work == "" {
		return nil
	}
	if filepath.Dir(work) != "/Applications" || !strings.HasPrefix(filepath.Base(work), ".hub-update-") {
		return errors.New("invalid recovery path")
	}
	old := filepath.Join(work, "old.app")
	if _, e := os.Stat(old); e == nil {
		if _, e = os.Stat(app); os.IsNotExist(e) {
			if e = os.Rename(old, app); e != nil {
				return e
			}
		}
		if e = cmd("/usr/bin/codesign", "--verify", "--deep", "--strict", app); e != nil {
			failed := filepath.Join(work, "failed.app")
			if r := os.Rename(app, failed); r != nil {
				return r
			}
			if r := os.Rename(old, app); r != nil {
				os.Rename(failed, app)
				return r
			}
		}
	} else if _, e = os.Stat(app); e != nil {
		return errors.New("app missing; restore Previous.app")
	}
	os.RemoveAll(work)
	os.Remove(filepath.Join(dir, "swap-path"))
	return nil
}
// Relaunch an application bundle explicitly through LaunchServices, not a document
// or a Unix executable. No shell, Terminal, or .command installer is involved.
func relaunchHub() {
	if e := cmd("/usr/bin/open", "-n", "-a", app); e != nil {
		fmt.Println("Hub relaunch:", e)
	}
}

func install(m Manifest) (err error) {
	restart := false
	defer func() {
		if restart {
			relaunchHub()
		}
	}()
	unlock, e := lock(filepath.Join(base, "update-apply.lock"))
	if e != nil {
		return e
	}
	defer unlock()
	worker, e := lock(filepath.Join(base, "worker.lock"))
	if e != nil {
		return errors.New("идёт загрузка фильмов или настройка")
	}
	defer worker() // prevent new worker from starting during replacement
	playback, e := lock(filepath.Join(base, "playback.lock"))
	if e != nil {
		return errors.New("открыт встроенный видеоплеер")
	}
	defer playback()
	if len(pids(`^/Applications/Family Hub[.]app/Contents/MacOS/familyhub-engine play( |$)`)) > 0 {
		return errors.New("идёт просмотр фильма")
	}
	identity,e:=signingIdentity()
	if e!=nil{return e}
	if e=verifyLocalIdentity(identity);e!=nil{return e}
	if e = verifiedFile(filepath.Join(dir, "pending-engine"), m); e != nil {
		return e
	}
	if !strings.Contains(out("/usr/bin/file", filepath.Join(dir, "pending-engine")), "x86_64") {
		return errors.New("неверная архитектура")
	}
	// Prepare and sign the replacement while the existing window is still visible.
	// Preserve the installed application, bundle ID, path, user data and worker plist.
	work, e := os.MkdirTemp("/Applications", ".hub-update-")
	if e != nil {
		return e
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(work)
		}
	}()
	stage := filepath.Join(work, "new.app")
	old := filepath.Join(work, "old.app")
	if e = cmd("/usr/bin/ditto", app, stage); e != nil {
		return e
	}
	b, e := os.ReadFile(filepath.Join(dir, "pending-engine"))
	if e != nil {
		return e
	}
	target := filepath.Join(stage, "Contents", "MacOS", "familyhub-engine")
	if e = atomic(target, b, 0755); e != nil {
		return e
	}
	p := filepath.Join(stage, "Contents", "Info.plist")
	for k, val := range map[string]string{"CFBundleShortVersionString": m.Version, "CFBundleVersion": m.Version, "CFBundleDisplayName": "Hub", "CFBundleName": "Hub", "CFBundleExecutable": "FamilyHub", "CFBundlePackageType": "APPL"} {
		if e = setPlist(p, k, val); e != nil {
			return e
		}
	}
	if e = signHubCode(target,"local.familyhub.engine",identity); e != nil {
		return e
	}
	// The engine's signature and original SHA-256 were verified before staging.
	// Its embedded launcher is therefore authenticated by the same release signature.
	if v, _ := version(m.Version); v >= nativeEditVersion {
		encoded, err := exec.Command(target, "--native-launcher").Output()
		if err != nil { return fmt.Errorf("embedded native launcher: %w", err) }
		bin, err := decodeNativeLauncher(strings.TrimSpace(string(encoded)))
		if err != nil { return err }
		nativeTarget := filepath.Join(stage, "Contents", "MacOS", "FamilyHub")
		if e = atomic(nativeTarget, bin, 0755); e != nil { return e }
		if e = signHubCode(nativeTarget,"local.familyhub.launcher",identity); e != nil { return e }
		marker := filepath.Join(stage, nativeEditMarker)
		if e = os.MkdirAll(filepath.Dir(marker), 0755); e != nil { return e }
		if e = atomic(marker, []byte("1\n"), 0644); e != nil { return e }
	}
	if identity!=""{
		marker:=filepath.Join(stage,signingMarker)
		if e=os.MkdirAll(filepath.Dir(marker),0755);e!=nil{return e}
		if e=atomic(marker,[]byte(identity+"\n"),0644);e!=nil{return e}
	}
	bundleID:=out("/usr/libexec/PlistBuddy","-c","Print :CFBundleIdentifier",p)
	if identity!=""&&!signingIdentifierRE.MatchString(bundleID){return errors.New("Не удалось определить исходный идентификатор Hub")}
	if e = signHubCode(stage,bundleID,identity); e != nil {
		return e
	}
	if e = cmd("/usr/bin/codesign", "--verify", "--deep", "--strict", stage); e != nil {
		return e
	}
	if out(target, "--version") != m.Version {
		return errors.New("новое ядро не запускается")
	}
	backup := filepath.Join(dir, "Previous.app")
	backupTemp := filepath.Join(dir, "Previous.new.app")
	os.RemoveAll(backupTemp)
	if e = cmd("/usr/bin/ditto", app, backupTemp); e != nil {
		return e
	}
	os.RemoveAll(backup)
	if e = os.Rename(backupTemp, backup); e != nil {
		return e
	}
	// Only close the GUI once staging, validation and backup have succeeded.
	restart, e = closeIdle(fastMode())
	if e != nil {
		return e
	}
	if len(pids(wp)) > 0 || len(pids(ep)) > 0 {
		return errors.New("Hub был открыт во время установки")
	}
	if e = atomic(filepath.Join(dir, "swap-path"), []byte(work), 0600); e != nil {
		return e
	}
	defer func() {
		if !keep {
			os.Remove(filepath.Join(dir, "swap-path"))
		}
	}()
	if e = os.Rename(app, old); e != nil {
		return e
	}
	if e = os.Rename(stage, app); e != nil {
		if r := os.Rename(old, app); r != nil {
			keep = true
			return fmt.Errorf("%v; резервная копия: %s", e, old)
		}
		return e
	}
	if e = cmd("/usr/bin/codesign", "--verify", "--deep", "--strict", app); e != nil {
		os.Rename(app, stage)
		if r := os.Rename(old, app); r != nil {
			keep = true
			return fmt.Errorf("%v; резервная копия: %s", e, old)
		}
		return e
	}
	clearPending()
	if identity!=""{status("Hub "+m.Version+" установлен с постоянной подписью.")}else{status("Hub " + m.Version + " установлен.")}
	return nil
}
func fastMode() bool {
	return strings.TrimSpace(string(read("fast-check"))) == "1"
}

func run() error {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "amd64" {
		return errors.New("Только Intel macOS")
	}
	home, _ = os.UserHomeDir()
	base = filepath.Join(home, "Library", "Application Support", "Family Hub")
	dir = filepath.Join(base, "updater")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	release, e := lock(filepath.Join(dir, "updater.lock"))
	if e != nil {
		return nil
	}
	defer release()
	repo := strings.TrimSpace(string(read("repo.txt")))
	if !repoRE.MatchString(repo) {
		return errors.New("репозиторий не настроен")
	}
	if e = recoverSwap(); e != nil {
		return e
	}
	cv, e := installed()
	if e != nil {
		return errors.New("установленный Hub не найден")
	}
	cur, _ := version(cv)
	if len(os.Args) > 1 && os.Args[1] == "--install-local" {
		if len(os.Args) != 3 {
			return errors.New("укажите папку пакета")
		}
		src := os.Args[2]
		body, e := os.ReadFile(filepath.Join(src, "hub-manifest.json"))
		if e != nil {
			return e
		}
		sig, e := os.ReadFile(filepath.Join(src, "hub-manifest.sig"))
		if e != nil {
			return e
		}
		m, e := verify(read("public.pem"), body, sig)
		if e != nil {
			return e
		}
		v, _ := version(m.Version)
		if v < cur {
			return errors.New("откат версии запрещён")
		}
		if v == cur && !needsNativeRepair(cur) {
			status("Hub " + cv + " уже установлен.")
			return nil
		}
		if e = verifiedFile(filepath.Join(src, "familyhub-engine"), m); e != nil {
			return e
		}
		bin, e := os.ReadFile(filepath.Join(src, "familyhub-engine"))
		if e != nil {
			return e
		}
		for n, b := range map[string][]byte{"pending-engine": bin, "pending.json": body, "pending.sig": sig} {
			if e = atomic(filepath.Join(dir, n), b, 0600); e != nil {
				return e
			}
		}
		os.Chmod(filepath.Join(dir, "pending-engine"), 0700)
		return install(m)
	}
	force := len(read("check-now")) > 0
	os.Remove(filepath.Join(dir, "check-now"))
	last, _ := strconv.ParseInt(strings.TrimSpace(string(read("last-check"))), 10, 64)
	if force || needsNativeRepair(cur) || time.Since(time.Unix(last, 0)) >= checkInterval(fastMode()) {
		if e = check(repo, cur); e != nil {
			status("Не удалось проверить обновления; повторим автоматически.")
			fmt.Println(e)
		} else {
			atomic(filepath.Join(dir, "last-check"), []byte(strconv.FormatInt(time.Now().Unix(), 10)), 0600)
		}
	}
	if m, e := pending(); e == nil {
		v, _ := version(m.Version)
		if !shouldInstall(v, cur, needsNativeRepair(cur)) {
			clearPending()
			return nil
		}
		if e = install(m); e != nil {
			status("Hub " + m.Version + ": " + e.Error())
		}
	}
	return nil
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
