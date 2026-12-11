package main

import (
 "encoding/json"
 "errors"
 "fmt"
 "os"
 "os/exec"
 "path/filepath"
 "runtime"
 "time"
)

const fnLabel = "local.familyhub.keyboard"
func fnBundle() string { return filepath.Join(base,"Hub Keyboard.app") }
func fnExecutable() string { return filepath.Join(fnBundle(),"Contents","MacOS","HubKeyboard") }
func fnPlist() string { return filepath.Join(home,"Library","LaunchAgents",fnLabel+".plist") }
func fnDisabled() string { return filepath.Join(base,"fn-disabled") }
func fnDomain() string { return fmt.Sprintf("gui/%d",os.Getuid()) }
func fnRequestPath() string { return filepath.Join(base,"fn-request-permission") }

func fnAgentPlist(exe string) string {
 return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>--hub-fn-agent-v1</string></array>
<key>RunAtLoad</key><true/><key>KeepAlive</key><true/><key>ThrottleInterval</key><integer>10</integer>
</dict></plist>`,fnLabel,xmlEsc(exe))
}
const fnInfoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>local.familyhub.keyboard</string>
<key>CFBundleExecutable</key><string>HubKeyboard</string>
<key>CFBundleName</key><string>Hub Keyboard</string>
<key>CFBundleDisplayName</key><string>Hub Keyboard</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleVersion</key><string>1</string>
<key>CFBundleShortVersionString</key><string>1.0</string>
<key>LSMinimumSystemVersion</key><string>12.0</string>
<key>LSUIElement</key><true/>
</dict></plist>`

func fnCommand(name string,args ...string) error {
 b,e:=exec.Command(name,args...).CombinedOutput()
 if e!=nil{return fmt.Errorf("%s: %w: %s",name,e,string(b))}
 return nil
}

// Install once. Keep the helper's executable and signature unchanged across
// normal Hub releases, so an input-monitoring grant is not needlessly invalidated.
func installFnBundle() (bool,error) {
 if fileExists(fnExecutable()) {
  return false,fnCommand("/usr/bin/codesign","--verify","--strict",fnBundle())
 }
 if _,e:=os.Lstat(fnBundle());e==nil{return false,errors.New("Не удалось проверить существующую службу Hub Keyboard")}
 source:=filepath.Join(appPath(),"Contents","MacOS","FamilyHub")
 if e:=fnCommand("/usr/bin/codesign","--verify","--strict",source);e!=nil{return false,e}
 binary,e:=os.ReadFile(source)
 if e!=nil{return false,e}
 work,e:=os.MkdirTemp(base,".fn-install-")
 if e!=nil{return false,e}
 defer os.RemoveAll(work)
 stage:=filepath.Join(work,"Hub Keyboard.app")
 mac:=filepath.Join(stage,"Contents","MacOS")
 if e=os.MkdirAll(mac,0700);e!=nil{return false,e}
 if e=os.WriteFile(filepath.Join(mac,"HubKeyboard"),binary,0700);e!=nil{return false,e}
 if e=os.WriteFile(filepath.Join(stage,"Contents","Info.plist"),[]byte(fnInfoPlist),0600);e!=nil{return false,e}
 if e=fnCommand("/usr/bin/codesign","--force","--sign","-","--identifier",fnLabel,stage);e!=nil{return false,e}
 if e=fnCommand("/usr/bin/codesign","--verify","--strict",stage);e!=nil{return false,e}
 if e=os.Rename(stage,fnBundle());e!=nil{return false,e}
 return true,nil
}
func ensureFnKeyboard() error {
 if runtime.GOOS!="darwin"||runtime.GOARCH!="amd64"||os.Getenv("FH_TEST_HOME")!="" {return nil}
 if appPath()!="/Applications/Family Hub.app" {return errors.New("Установите Hub в папку Программы")}
 unlock,e:=lock("fn-install",false)
 if e!=nil{return e}
 defer unlock()
 if fileExists(fnDisabled()){return nil}
 fresh,e:=installFnBundle()
 if e!=nil{return e}
 if fresh{if e=os.WriteFile(fnRequestPath(),[]byte("1"),0600);e!=nil{return e}}
 if exec.Command("/bin/launchctl","print",fnDomain()+"/"+fnLabel).Run()==nil{return nil}
 if e=os.MkdirAll(filepath.Dir(fnPlist()),0700);e!=nil{return e}
 if e=os.WriteFile(fnPlist(),[]byte(fnAgentPlist(fnExecutable())),0600);e!=nil{return e}
 if e=fnCommand("/bin/launchctl","enable",fnDomain()+"/"+fnLabel);e!=nil{return e}
 return fnCommand("/bin/launchctl","bootstrap",fnDomain(),fnPlist())
}
func toggleFnKeyboard(on bool) error {
 if runtime.GOOS!="darwin"{return errors.New("Только macOS")}
 if on{
  if e:=os.Remove(fnDisabled());e!=nil&&!os.IsNotExist(e){return e}
  if e:=ensureFnKeyboard();e!=nil{return e}
  return os.WriteFile(fnRequestPath(),[]byte("1"),0600)
 }
 unlock,e:=lock("fn-install",false)
 if e!=nil{return e}
 defer unlock()
 if e=os.WriteFile(fnDisabled(),[]byte("1"),0600);e!=nil{return e}
 _=os.Remove(fnRequestPath())
 if exec.Command("/bin/launchctl","print",fnDomain()+"/"+fnLabel).Run()==nil{
  if e=fnCommand("/bin/launchctl","bootout",fnDomain()+"/"+fnLabel);e!=nil{return e}
 }
 if e=os.Remove(fnPlist());e!=nil&&!os.IsNotExist(e){return e}
 return nil
}
func fnKeyboardStatus() string {
 if fileExists(fnDisabled()){return "Выключено"}
 var s struct{State string;At int64}
 b,e:=os.ReadFile(filepath.Join(base,"fn-status.json"))
 if e==nil&&json.Unmarshal(b,&s)==nil&&time.Now().Unix()-s.At<20&&s.At<=time.Now().Unix()+5{
  switch s.State{
  case "ready":return "Включено. Fn закрывает активную программу."
  case "permission":return "Нужно разрешение macOS: Мониторинг ввода → Hub Keyboard."
  case "unavailable":return "Мониторинг недоступен. Проверьте разрешение и перезапустите службу."
  }
 }
 if b,e:=os.ReadFile(filepath.Join(base,"fn-install-error.txt"));e==nil&&len(b)>0{return "Не удалось запустить службу: "+string(b)}
 return "Подготавливается служба клавиатуры…"
}
func configureFnKeyboardAtStartup(){
 if e:=ensureFnKeyboard();e!=nil{_ = os.WriteFile(filepath.Join(base,"fn-install-error.txt"),[]byte(e.Error()),0600)}else{_ = os.Remove(filepath.Join(base,"fn-install-error.txt"))}
}
func fnPrivacySettings() error {
 if !fileExists(fnExecutable()){return errors.New("Сначала включите службу клавиатуры")}
 return open("x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent")
}
