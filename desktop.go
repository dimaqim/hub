package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	// Use a non-bundled copy of the exact signed launcher for headless work.
	// LaunchServices must not register each short-lived helper as Hub.app.
	sum:=sha256.Sum256(b)
	dir:=filepath.Join(base,"bin")
	if e=os.MkdirAll(dir,0700);e!=nil{return nil,e}
	helper:=filepath.Join(dir,"hub-native-"+hex.EncodeToString(sum[:]))
	existing,readErr:=os.ReadFile(helper)
	if readErr!=nil || !bytes.Equal(existing,b) {
		tmp,err:=os.CreateTemp(dir,".hub-native-")
		if err!=nil{return nil,err}
		defer os.Remove(tmp.Name())
		if _,err=tmp.Write(b);err!=nil{tmp.Close();return nil,err}
		if err=tmp.Chmod(0700);err!=nil{tmp.Close();return nil,err}
		if err=tmp.Close();err!=nil{return nil,err}
		if err=os.Rename(tmp.Name(),helper);err!=nil{return nil,err}
	}
	ctx,cancel := context.WithTimeout(context.Background(),12*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx,helper,append([]string{"--hub-desktop-control-v1"},args...)...)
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
	if kind != "safari" && kind != "telegram" && kind != "youtube" { return errors.New("Неизвестная программа") }
	if !on {
		if kind=="youtube" {kind="safari"}
		_,e := desktopHelper("quit",kind); return e
	}
	if kind == "youtube" { return open("-a","Safari","https://www.youtube.com/") }
	if kind == "safari" { return open("-a","Safari","https://www.google.com/") }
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
	for _,part := range strings.Split(rel,"/") {
		if strings.HasPrefix(part,".") { return "",errors.New("Скрытые папки недоступны") }
	}
	return p,nil
}
func trashMediaFolder(rel string) error {
	p,e := mediaFolderPath(rel)
	if e != nil { return e }
	// Trash exactly the selected folder; never remove any ancestor or sibling.
	_,e = desktopHelper("trash",p)
	return e
}
