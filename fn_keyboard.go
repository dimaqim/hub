package main

import (
 "encoding/json"
 "errors"
 "fmt"
 "os"
 "os/exec"
 "path/filepath"
 "runtime"
 "strings"
 "strconv"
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
<key>CFBundleVersion</key><string>3</string>
<key>CFBundleShortVersionString</key><string>3.0</string>
<key>LSMinimumSystemVersion</key><string>12.0</string>
<key>LSUIElement</key><true/>
</dict></plist>`

func fnCommand(name string,args ...string) error {
 b,e:=exec.Command(name,args...).CombinedOutput()
 if e!=nil{return fmt.Errorf("%s: %w: %s",name,e,string(b))}
 return nil
}

// Replace only on an explicit helper version change, not every Hub update.
func fnInstalledVersion() string {
 b,e:=exec.Command("/usr/libexec/PlistBuddy","-c","Print :CFBundleVersion",filepath.Join(fnBundle(),"Contents","Info.plist")).Output()
 if e!=nil{return ""};return strings.TrimSpace(string(b))
}
func installFnBundle() (bool,error) {
 existing:=fileExists(fnExecutable())
 if existing {
  if e:=fnCommand("/usr/bin/codesign","--verify","--strict",fnBundle());e!=nil{return false,e}
  if fnInstalledVersion()=="3"{return false,nil}
 }else if _,e:=os.Lstat(fnBundle());e==nil{return false,errors.New("Не удалось проверить существующую службу Hub Keyboard")}
 source:=filepath.Join(appPath(),"Contents","MacOS","FamilyHub")
 if e:=fnCommand("/usr/bin/codesign","--verify","--strict",source);e!=nil{return false,e}
 binary,e:=os.ReadFile(source)
 if e!=nil{return false,e}
 work,e:=os.MkdirTemp(base,".fn-install-")
 if e!=nil{return false,e}
 cleanup:=true
 defer func(){if cleanup{_ = os.RemoveAll(work)}}()
 stage:=filepath.Join(work,"Hub Keyboard.app")
 mac:=filepath.Join(stage,"Contents","MacOS")
 if e=os.MkdirAll(mac,0700);e!=nil{return false,e}
 if e=os.WriteFile(filepath.Join(mac,"HubKeyboard"),binary,0700);e!=nil{return false,e}
 if e=os.WriteFile(filepath.Join(stage,"Contents","Info.plist"),[]byte(fnInfoPlist),0600);e!=nil{return false,e}
 if e=fnCommand("/usr/bin/codesign","--force","--sign","-","--identifier",fnLabel,stage);e!=nil{return false,e}
 if e=fnCommand("/usr/bin/codesign","--verify","--strict",stage);e!=nil{return false,e}
 if existing{
  loaded:=exec.Command("/bin/launchctl","print",fnDomain()+"/"+fnLabel).Run()==nil
  if loaded{if e=fnCommand("/bin/launchctl","bootout",fnDomain()+"/"+fnLabel);e!=nil{return false,e}}
  backup:=filepath.Join(work,"Previous Hub Keyboard.app")
  if e=os.Rename(fnBundle(),backup);e!=nil{
   if loaded{_ = fnCommand("/bin/launchctl","bootstrap",fnDomain(),fnPlist())}
   return false,e
  }
  if e=os.Rename(stage,fnBundle());e!=nil{
   if restore:=os.Rename(backup,fnBundle());restore!=nil{
    // Preserve the backup outside the deferred temporary-directory cleanup.
    saved:=filepath.Join(base,"Hub Keyboard recovery.app")
    if move:=os.Rename(backup,saved);move!=nil{cleanup=false;return false,fmt.Errorf("Резервная копия сохранена в %s: %w; %v",backup,restore,move)}
    return false,fmt.Errorf("Резервная копия службы сохранена: %w",restore)
   }
   if loaded{_ = fnCommand("/bin/launchctl","bootstrap",fnDomain(),fnPlist())}
   return false,e
  }
 }else if e=os.Rename(stage,fnBundle());e!=nil{return false,e}
 _=os.Remove(filepath.Join(base,"fn-status.json"))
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
 if fnInstalledVersion()=="2"||fnInstalledVersion()=="3"{if e=fnCommand(fnExecutable(),"--hub-fn-restore-v2");e!=nil{return fmt.Errorf("Служба остановлена, но не удалось восстановить клавиши: %w",e)}}
 if e=os.Remove(fnPlist());e!=nil&&!os.IsNotExist(e){return e}
 return nil
}
func fnKeyboardStatus() string {
 if fileExists(fnDisabled()){return "Выключено"}
 var s struct{State string;At int64;Version int;Fn bool;Keys bool;Detail string}
 b,e:=os.ReadFile(filepath.Join(base,"fn-status.json"))
 if e==nil&&json.Unmarshal(b,&s)==nil&&time.Now().Unix()-s.At<20&&s.At<=time.Now().Unix()+5{
  switch s.State{
  case "ready-v3":return "Служба v3 активна. Fn подключён, назначения F3/F4/F7 подтверждены macOS. Проверьте клавиши."
  case "ready","ready-v2","fn-only":return "Мониторинг Fn подключён. F3/F4/F7 ещё не подтверждены. "+s.Detail+" Если не работают, нажмите «Перезапустить службу»."
  case "keys-only":return "F3/F4/F7 настроены. Для Fn необходимо разрешение «Мониторинг ввода» и перезапуск службы."
  case "permission":return "Нет действующего разрешения macOS. Удалите старую запись Hub Keyboard из «Мониторинга ввода», добавьте текущую службу и нажмите «Перезапустить службу»."
  case "unavailable":return "Мониторинг недоступен. Проверьте разрешение и перезапустите службу."
  }
 }
 if b,e:=os.ReadFile(filepath.Join(base,"fn-install-error.txt"));e==nil&&len(b)>0{return "Не удалось запустить службу: "+string(b)}
 return "Подготавливается служба клавиатуры…"
}
func configureFnKeyboardAtStartup(){
 if e:=ensureFnKeyboard();e!=nil{_ = os.WriteFile(filepath.Join(base,"fn-install-error.txt"),[]byte(e.Error()),0600)}else{_ = os.Remove(filepath.Join(base,"fn-install-error.txt"))}
}
func repairFnKeyboard() error {
 if runtime.GOOS!="darwin"||runtime.GOARCH!="amd64"{return errors.New("Только установленный Intel Hub")}
 if fileExists(fnDisabled()){return errors.New("Сначала включите горячие клавиши")}
 if e:=ensureFnKeyboard();e!=nil{return e}
 unlock,e:=lock("fn-install",false)
 if e!=nil{return e}
 defer unlock()
 _=os.Remove(filepath.Join(base,"fn-status.json"))
 if e=os.WriteFile(fnRequestPath(),[]byte("1"),0600);e!=nil{return e}
 return fnCommand("/bin/launchctl","kickstart","-k",fnDomain()+"/"+fnLabel)
}
func fnPrivacySettings() error {
 if !fileExists(fnExecutable()){return errors.New("Сначала включите службу клавиатуры")}
 return open("x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent")
}

// A short-lived local signal lets a running or newly opened Hub go straight
// to the cinema. No URL or command is supplied by the caller.
func consumeCinemaRequest() bool {
 path:=filepath.Join(base,"open-cinema")
 b,e:=os.ReadFile(path)
 if e!=nil{return false}
 if e=os.Remove(path);e!=nil{return false}
 at,e:=strconv.ParseInt(strings.TrimSpace(string(b)),10,64)
 now:=time.Now().Unix()
 return e==nil&&at<=now+5&&at>=now-120
}
