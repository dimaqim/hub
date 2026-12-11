package main

import (
 "encoding/xml"
 "io"
 "strings"
 "testing"
)
func TestFnAgentPlist(t *testing.T){
 path:="/Users/test/Library/Application Support/Family Hub & test/Hub Keyboard.app/Contents/MacOS/HubKeyboard"
 data:=fnAgentPlist(path)
 dec:=xml.NewDecoder(strings.NewReader(data))
 found:=false
 for {
  tok,e:=dec.Token()
  if e==io.EOF{break}
  if e!=nil{t.Fatal(e)}
  if s,ok:=tok.(xml.CharData);ok&&string(s)==path{found=true}
 }
 if !found||!strings.Contains(data,"--hub-fn-agent-v1")||!strings.Contains(data,"<key>RunAtLoad</key><true/>")||!strings.Contains(data,"<key>KeepAlive</key><true/>"){t.Fatal(data)}
 if !strings.Contains(fnInfoPlist,"<key>LSUIElement</key><true/>")||!strings.Contains(fnInfoPlist,fnLabel){t.Fatal("helper identity or Dock policy missing")}
}
