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

const directLabel="local.familyhub.directkeys"
func directPlist()string{return filepath.Join(home,"Library","LaunchAgents",directLabel+".plist")}
func directAgentPlist(exe string)string{return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>%s</string>
<key>ProgramArguments</key><array><string>%s</string><string>direct-keys</string></array>
<key>RunAtLoad</key><true/>
<key>StartInterval</key><integer>15</integer>
<key>ThrottleInterval</key><integer>10</integer>
</dict></plist>`,directLabel,xmlEsc(exe))}
func applyDirectKeys()error{
 if runtime.GOOS!="darwin"||runtime.GOARCH!="amd64"||os.Getenv("FH_TEST_HOME")!=""{return nil}
 u,e:=lock("direct-keys",true);if e!=nil{return nil};defer u()
 action:="direct-keys"
 if fileExists(fnDisabled()){action="direct-restore"}else{
  // Do not suppress media actions until the existing Fn listener is live.
  var s struct{Version int;Fn bool;At int64}
  b,e:=os.ReadFile(filepath.Join(base,"fn-status.json"))
  if e!=nil||json.Unmarshal(b,&s)!=nil||s.Version!=3||!s.Fn||time.Now().Unix()-s.At>20||s.At>time.Now().Unix()+5{
   action="direct-restore"
   _=os.WriteFile(filepath.Join(base,"fn-direct-error.txt"),[]byte("Ожидаем действующую службу Hub Keyboard v3. Fn должна работать."),0600)
   _,_=desktopHelper(action)
   return nil
  }
 }
 _=os.Remove(filepath.Join(base,"fn-direct-error.txt"))
 _,e=desktopHelper(action)
 return e
}
func ensureDirectKeys()error{
 if runtime.GOOS!="darwin"||runtime.GOARCH!="amd64"||os.Getenv("FH_TEST_HOME")!=""{return nil}
 if appPath()!="/Applications/Family Hub.app"{return errors.New("Только установленный Hub")}
 u,e:=lock("direct-install",false);if e!=nil{return e};defer u()
 if e=os.MkdirAll(filepath.Dir(directPlist()),0700);e!=nil{return e}
 exe:=filepath.Join(appPath(),"Contents","MacOS","familyhub-engine")
 if e=os.WriteFile(directPlist(),[]byte(directAgentPlist(exe)),0600);e!=nil{return e}
 target:=fnDomain()+"/"+directLabel
 if exec.Command("/bin/launchctl","print",target).Run()!=nil{
  if e=fnCommand("/bin/launchctl","enable",target);e!=nil{return e}
  if e=fnCommand("/bin/launchctl","bootstrap",fnDomain(),directPlist());e!=nil{return e}
 }
 return applyDirectKeys()
}
func directKeysStatus()string{
 if fileExists(fnDisabled()){return "Горячие клавиши отключены."}
 var s struct{State,Detail string;Found,Verified int;At int64}
 if b,e:=os.ReadFile(filepath.Join(base,"fn-direct-error.txt"));e==nil&&len(b)>0{return string(b)}
 b,e:=os.ReadFile(filepath.Join(base,"fn-direct-status.json"))
 if e==nil&&json.Unmarshal(b,&s)==nil&&time.Now().Unix()-s.At<60&&s.At<=time.Now().Unix()+5{
  return fmt.Sprintf("%s · HID: %d из %d",s.Detail,s.Verified,s.Found)
 }
 if b,e:=os.ReadFile(filepath.Join(base,"fn-direct-error.txt"));e==nil&&len(b)>0{return string(b)}
 return "Проверка встроенной клавиатуры ещё не завершена."
}
func configureDirectKeys(){
 if e:=ensureDirectKeys();e!=nil{_ = os.WriteFile(filepath.Join(base,"fn-direct-error.txt"),[]byte(e.Error()),0600)}else{_ = os.Remove(filepath.Join(base,"fn-direct-error.txt"))}
}
func openFunctionKeySettings()error{
 return open("x-apple.systempreferences:com.apple.preference.keyboard")
}
