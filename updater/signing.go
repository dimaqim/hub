package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const signingPinName = "local-signing-identity"
const signingMarker = "Contents/Resources/hub-local-signing"
var signingHashRE = regexp.MustCompile(`^[A-Fa-f0-9]{40}$`)
var signingIdentifierRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,255}$`)

// Never silently revert a previously configured signing identity to ad hoc.
// The pin contains only the public certificate fingerprint, never a private key.
func signingIdentity() (string,error) {
	pin,err:=os.ReadFile(filepath.Join(dir,signingPinName))
	if err!=nil&&!os.IsNotExist(err){return "",err}
	previous,err:=os.ReadFile(filepath.Join(app,signingMarker))
	if err!=nil&&!os.IsNotExist(err){return "",err}
	return resolveSigningIdentity(string(pin),string(previous))
}
func resolveSigningIdentity(pin,previous string)(string,error){
	pin=strings.ToUpper(strings.TrimSpace(pin))
	previous=strings.ToUpper(strings.TrimSpace(previous))
	if pin!=""&&!signingHashRE.MatchString(pin){return "",errors.New("Некорректный отпечаток постоянной подписи Hub")}
	if previous!=""&&!signingHashRE.MatchString(previous){return "",errors.New("Некорректная предыдущая подпись Hub")}
	if previous!=""{
		if pin!=""&&pin!=previous{return "",errors.New("Сертификат Hub изменился; обновление остановлено")}
		return previous,nil
	}
	return pin,nil
}
func certificateRequirement(id,identity string)(string,error){
	if !signingIdentifierRE.MatchString(id)||!signingHashRE.MatchString(identity){return "",errors.New("Некорректная идентичность подписи")}
	return fmt.Sprintf("identifier %q and certificate leaf = H%q",id,strings.ToUpper(identity)),nil
}
func verifyLocalIdentity(identity string)error{
	if identity==""{return nil}
	ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second);defer cancel()
	b,e:=exec.CommandContext(ctx,"/usr/bin/security","find-identity","-v","-p","codesigning").Output()
	if e!=nil{return errors.New("Не удалось проверить сертификат в Связке ключей")}
	for _,line:=range strings.Split(string(b),"\n"){
		f:=strings.Fields(line)
		if len(f)>=3&&strings.EqualFold(f[1],identity){return nil}
	}
	return errors.New("Постоянный сертификат Hub недоступен. Проверьте Связку ключей; старая версия сохранена")
}
func signHubCode(path,id,identity string)error{
	if identity==""{return cmd("/usr/bin/codesign","--force","--sign","-",path)}
	req,e:=certificateRequirement(id,identity)
	if e!=nil{return e}
	ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
	b,e:=exec.CommandContext(ctx,"/usr/bin/codesign","--force","--sign",identity,"--timestamp=none","--identifier",id,"--requirements","=designated => "+req,path).CombinedOutput()
	if e!=nil{return fmt.Errorf("Не удалось подписать Hub постоянным сертификатом: %w: %s",e,strings.TrimSpace(string(b)))}
	return cmd("/usr/bin/codesign","--verify","--strict","-R="+req,path)
}
func needsSigningRepair()bool{
	identity,e:=signingIdentity()
	if e!=nil{return false}
	if identity==""{return false}
	return !strings.EqualFold(strings.TrimSpace(string(readAppSigningMarker())),identity)
}
func readAppSigningMarker()[]byte{b,_:=os.ReadFile(filepath.Join(app,signingMarker));return b}
