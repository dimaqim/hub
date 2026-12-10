package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const localIdentityName = "Hub Local Signing"
const localIdentityPin = "local-signing-identity"
const installedIdentityMarker = "Contents/Resources/hub-local-signing"
var localIdentityLine=regexp.MustCompile(`^\s*[0-9]+\)\s+([A-Fa-f0-9]{40})\s+"Hub Local Signing"\s*$`)
var localIdentityHash=regexp.MustCompile(`^[A-Fa-f0-9]{40}$`)

func findHubIdentity(output string)(string,error){
	found:=""
	for _,line:=range strings.Split(output,"\n"){
		match:=localIdentityLine.FindStringSubmatch(line)
		if match==nil{continue}
		next:=strings.ToUpper(match[1])
		if found!=""&&found!=next{return "",errors.New("Найдено несколько сертификатов Hub Local Signing. Оставьте один в Связке ключей.")}
		found=next
	}
	if found==""{return "",errors.New("Создайте сертификат Hub Local Signing типа Code Signing в Связке ключей. Если он уже создан, проверьте доверие для подписи кода.")}
	return found,nil
}
func stableSigningStatus()string{
	dir:=filepath.Join(base,"updater")
	if !fileExists(filepath.Join(dir,quietUpdaterMarker)){return "Подготавливается новая служба обновлений."}
	pin,_:=os.ReadFile(filepath.Join(dir,localIdentityPin))
	current,_:=os.ReadFile(filepath.Join(appPath(),installedIdentityMarker))
	if localIdentityHash.MatchString(strings.TrimSpace(string(current)))&& (len(pin)==0||strings.EqualFold(strings.TrimSpace(string(pin)),strings.TrimSpace(string(current)))){return "Постоянная подпись установлена. После первого разрешения macOS сможет узнавать Hub при обновлениях."}
	if len(pin)>0{return "Сертификат выбран. Ожидается установка с постоянной подписью. Смотрите статус обновления."}
	return "Используется временная подпись. macOS может повторно запросить доступ после обновления."
}
func requestStableSigning()error{
	if runtime.GOOS!="darwin"{return errors.New("Только macOS")}
	dir:=filepath.Join(base,"updater")
	if !fileExists(filepath.Join(dir,quietUpdaterMarker)){return errors.New("Служба обновлений ещё обновляется. Повторите после её готовности.")}
	pin:=filepath.Join(dir,localIdentityPin)
	current,_:=os.ReadFile(filepath.Join(appPath(),installedIdentityMarker))
	old,e:=os.ReadFile(pin)
	if e!=nil&&!os.IsNotExist(e){return e}
	if len(old)>0||len(current)>0{
		// Once selected, the identity is never replaced by another certificate.
		return os.WriteFile(filepath.Join(dir,"check-now"),[]byte("1"),0600)
	}
	ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
	b,e:=exec.CommandContext(ctx,"/usr/bin/security","find-identity","-v","-p","codesigning").Output()
	if e!=nil{return errors.New("Не удалось прочитать сертификаты Связки ключей")}
	identity,e:=findHubIdentity(string(b))
	if e!=nil{return e}
	f,e:=os.OpenFile(pin,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
	if e!=nil{return e}
	_,e=f.WriteString(identity+"\n")
	if e==nil{e=f.Sync()}
	closeErr:=f.Close()
	if e!=nil||closeErr!=nil{_ = os.Remove(pin);if e!=nil{return e};return closeErr}
	return os.WriteFile(filepath.Join(dir,"check-now"),[]byte("1"),0600)
}
