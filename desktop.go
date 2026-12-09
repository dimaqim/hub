package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type DesktopApp struct {
	Name string `json:"name"`
	PID int `json:"pid"`
	ID string `json:"id"`
	Kind string `json:"kind"`
	Icon string `json:"icon"`
}

// Only execute the installed native launcher when it advertises the helper.
// An older launcher ignores arguments and would otherwise open a second window.
func desktopHelper(args ...string) ([]byte,error) {
	if runtime.GOOS != "darwin" { return nil, errors.New("Только macOS") }
	bin := filepath.Join(appPath(),"Contents","MacOS","FamilyHub")
	b, e := os.ReadFile(bin)
	if e != nil || !bytes.Contains(b, []byte("--hub-desktop-control-v1")) {
		return nil, errors.New("Нативная оболочка ещё обновляется. Повторите после перезапуска Hub.")
	}
	ctx,cancel := context.WithTimeout(context.Background(),12*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx,bin,append([]string{"--hub-desktop-control-v1"},args...)...)
	out,e := c.Output()
	if e != nil { return nil, fmt.Errorf("macOS не выполнила действие: %w",e) }
	return out,nil
}

func desktopApps() ([]DesktopApp,error) {
	if runtime.GOOS != "darwin" { return []DesktopApp{},nil }
	out,e := desktopHelper("list")
	if e != nil { return nil,e }
	var apps []DesktopApp
	if e = json.Unmarshal(out,&apps); e != nil { return nil,e }
	if apps == nil { apps = []DesktopApp{} }
	return apps,nil
}

func desktopControl(kind string, on bool) error {
	if kind != "safari" && kind != "telegram" { return errors.New("Неизвестная программа") }
	if !on { _,e := desktopHelper("quit",kind); return e }
	if kind == "safari" { return open("-a","Safari") }
	if appInstalled("Telegram") { return open("-a","Telegram") }
	if appInstalled("Telegram Desktop") { return open("-a","Telegram Desktop") }
	return errors.New("Установите приложение Telegram")
}

func trashMedia(rel string) error {
	p,e := safePath(rel)
	if e != nil || !video[strings.ToLower(filepath.Ext(rel))] { return errors.New("Фильм не найден") }
	fi,e := os.Lstat(p)
	if e != nil || !fi.Mode().IsRegular() { return errors.New("Фильм не найден") }
	if _,e = desktopHelper("trash",p); e != nil { return e }
	// Remove only empty enclosing directories, never other media or the root.
	for parent := filepath.Dir(p); parent != library && strings.HasPrefix(parent,library+string(filepath.Separator)); parent = filepath.Dir(parent) {
		if e = os.Remove(parent); e != nil { break }
	}
	return nil
}

func emptySystemTrash() error {
	if runtime.GOOS != "darwin" { return errors.New("Только macOS") }
	ctx,cancel := context.WithTimeout(context.Background(),90*time.Second)
	defer cancel()
	out,e := exec.CommandContext(ctx,"/usr/bin/osascript","-e",`tell application "Finder" to empty trash`).CombinedOutput()
	if e != nil {
		return fmt.Errorf("Не удалось очистить корзину. Разрешите Hub управлять Finder в настройках безопасности macOS: %s",strings.TrimSpace(string(out)))
	}
	return nil
}

func mediaFolderPath(rel string) (string,error) {
	p,e := safePath(rel)
	if e != nil { return "",e }
	if p == library { return "",errors.New("Нельзя удалить корневую папку фильмов") }
	if e = checkDirectoryRoot(p); e != nil { return "",e }
	found := false
	e = filepath.WalkDir(p,func(path string,d os.DirEntry,err error) error {
		if err != nil { return err }
		if d.Type().IsRegular() && video[strings.ToLower(filepath.Ext(path))] && !strings.HasPrefix(d.Name(),".familyhub-") { found=true }
		return nil
	})
	if e != nil { return "",e }
	if !found { return "",errors.New("В папке нет фильмов") }
	return p,nil
}
func trashMediaFolder(rel string) error {
	p,e := mediaFolderPath(rel)
	if e != nil { return e }
	_,e = desktopHelper("trash",p)
	if e != nil { return e }
	for parent := filepath.Dir(p); parent != library && strings.HasPrefix(parent,library+string(filepath.Separator)); parent=filepath.Dir(parent) {
		if e = os.Remove(parent); e != nil { break }
	}
	return nil
}
