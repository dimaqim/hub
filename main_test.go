package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderAndPaths(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	id, e := folderID("https://drive.google.com/drive/folders/12345_abcdEF?usp=sharing")
	if e != nil || id != "12345_abcdEF" {
		t.Fatal(id, e)
	}
	for _, p := range []string{"../outside.mkv", "/etc/passwd", "a/../../b", ".familyhub-part-a"} {
		if _, e := safePath(p); e == nil {
			t.Fatalf("accepted %s", p)
		}
	}
	p, e := safePath("Во все тяжкие/Сезон 1/Серия 01.mkv")
	if e != nil || !strings.HasPrefix(p, library) {
		t.Fatal(p, e)
	}
	os.Symlink("/tmp", filepath.Join(library, "bad"))
	if _, e := safePath("bad/file.mkv"); e == nil {
		t.Fatal("symlink accepted")
	}
}
func TestDeliveryLedger(t *testing.T) {
	f := RemoteFile{Path: "Во все тяжкие/Сезон 1/Серия 01.mkv", ID: "abc", Size: 3, Hashes: map[string]string{"MD5": "900150983cd24fb0d6963f7d28e17f72"}}
	m := map[string]Delivery{keyOf(f): {Path: f.Path, ID: f.ID, Size: f.Size, Hash: hashOf(f)}}
	if !already(m, f) {
		t.Fatal("same file not skipped")
	}
	f.ID = "xyz"
	if !already(m, f) {
		t.Fatal("same bytes at same path not skipped")
	}
	f.Path = "Серия 02.mkv"
	if already(m, f) {
		t.Fatal("distinct path suppressed")
	}
}
func TestLocalAPI(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	p := filepath.Join(library, "Фильм.mp4")
	os.WriteFile(p, []byte("abc"), 0600)
	u, close, e := serve()
	if e != nil {
		t.Fatal(e)
	}
	defer close()
	r, e := http.Get(u + "api/state")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Body.Close()
	var v struct{ Movies []Media }
	if e = json.NewDecoder(r.Body).Decode(&v); e != nil || len(v.Movies) != 1 {
		t.Fatal(e, v)
	}
	req, _ := http.NewRequest("POST", u+"api/action", strings.NewReader(`{"action":"progress","path":"Фильм.mp4","progress":{"position":10,"duration":100}}`))
	req.Header.Set("X-Family-Hub", "1")
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if progressMap()["Фильм.mp4"].Position != 10 {
		t.Fatal("progress missing")
	}
	req, _ = http.NewRequest("POST", u+"api/action", strings.NewReader(`{"action":"download"}`))
	resp, e = http.DefaultClient.Do(req)
	if e != nil || resp.StatusCode != 403 {
		t.Fatal("unauthorized action accepted")
	}
	resp.Body.Close()
}
func TestWorkerDelivery(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	os.MkdirAll(filepath.Dir(rclone()), 0700)
	os.WriteFile(conf(), []byte("mock"), 0600)
	script := `#!/bin/sh
shift 2
case "$1" in
lsjson) printf '%s' '[{"Path":"Сериалы/Во все тяжкие/Сезон 1/Серия 01.mkv","ID":"a","Size":3,"Hashes":{"MD5":"900150983cd24fb0d6963f7d28e17f72"}}]' ;;
copyto) printf 'abc' > "$3" ;;
*) exit 1 ;;
esac
`
	os.WriteFile(rclone(), []byte(script), 0700)
	if e := worker(); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(library, "Сериалы", "Во все тяжкие", "Сезон 1", "Серия 01.mkv")
	b, e := os.ReadFile(p)
	if e != nil || string(b) != "abc" {
		t.Fatal(e, string(b))
	}
	os.Remove(p)
	if e := worker(); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("download repeated after deletion")
	}
	var m map[string]Delivery
	if e = read("deliveries.json", &m); e != nil || len(m) != 1 {
		t.Fatal(e, m)
	}
}

func TestDriveOAuthValidation(t *testing.T) {
	id := "123456789-test.apps.googleusercontent.com"
	secret := "GOCSPX-test_secret"
	if err := validateDriveOAuth(id, secret); err != nil {
		t.Fatal(err)
	}
	for _, v := range [][2]string{{"", secret}, {id, ""}, {"not-google", secret}, {id, "bad\nsecret"}, {id, "bad secret"}} {
		if validateDriveOAuth(v[0], v[1]) == nil {
			t.Fatal("invalid credentials accepted")
		}
	}
}

func TestDriveOAuthSetup(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	if err := os.MkdirAll(filepath.Dir(rclone()), 0700); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
conf="$2"
shift 2
case "$1" in
config)
  case " $* " in
  *" scope drive.readonly "*" client_id 123456789-test.apps.googleusercontent.com client_secret GOCSPX-test_secret "*) printf '[family]\ntype = drive\n' > "$conf" ;;
  *) exit 1 ;;
  esac ;;
lsjson) test -f "$conf" ;;
*) exit 1 ;;
esac
`
	if err := os.WriteFile(rclone(), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	s := Settings{Folder: "12345_abcdEF"}
	if err := setup(s, "123456789-test.apps.googleusercontent.com", "GOCSPX-test_secret"); err != nil {
		t.Fatal(err)
	}
	if config().Folder != s.Folder || !fileExists(conf()) {
		t.Fatal("remote not configured")
	}
	before, err := os.ReadFile(conf())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(rclone(), []byte("#!/bin/sh\necho rate_limit_exceeded >&2\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = setup(s, "123456789-test.apps.googleusercontent.com", "GOCSPX-test_secret"); err == nil || !strings.Contains(err.Error(), "Google ограничил") {
		t.Fatal("expected rate limit error", err)
	}
	after, err := os.ReadFile(conf())
	if err != nil || string(before) != string(after) {
		t.Fatal("existing remote overwritten after failed auth")
	}
}

func TestPlaybackUpdateLock(t *testing.T) {
	t.Setenv("FH_TEST_HOME", t.TempDir())
	initPaths()
	u, close, e := serve()
	if e != nil { t.Fatal(e) }
	defer close()
	set := func(on bool) {
		body := strings.NewReader(`{"action":"playback-state","on":` + map[bool]string{true:"true",false:"false"}[on] + `}`)
		req, _ := http.NewRequest("POST", u+"api/action", body)
		req.Header.Set("X-Family-Hub", "1")
		resp, e := http.DefaultClient.Do(req)
		if e != nil { t.Fatal(e) }
		defer resp.Body.Close()
		var result struct { OK bool `json:"ok"` }
		if e := json.NewDecoder(resp.Body).Decode(&result); e != nil || !result.OK { t.Fatal(result, e) }
	}
	set(true)
	if release, err := lock("playback", true); err == nil { release(); t.Fatal("playback lock not held") }
	set(false)
	release, err := lock("playback", true)
	if err != nil { t.Fatal(err) }
	release()
}

func TestIINAArgs(t *testing.T) {
	args := iinaArgs("/tmp/Мой фильм.mkv","/tmp/test.sock",Progress{Position:12.5})
	want := []string{"--no-stdin","--mpv-input-ipc-server=/tmp/test.sock","--mpv-save-position-on-quit=yes","--mpv-start=12.500","/tmp/Мой фильм.mkv"}
	if strings.Join(args,"|") != strings.Join(want,"|") { t.Fatal(args) }
	if strings.Contains(strings.Join(iinaArgs("/tmp/test.mkv","/tmp/test.sock",Progress{Position:12.5,Done:true}),"|"),"--mpv-start=") { t.Fatal("completed movie starts at old position") }
}
func TestMediaFolderValidation(t *testing.T) {
	t.Setenv("FH_TEST_HOME",t.TempDir())
	initPaths()
	folder := filepath.Join(library,"Series","Season 1")
	if e:=os.MkdirAll(folder,0700);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(filepath.Join(folder,"Episode 1.mkv"),[]byte("media"),0600);e!=nil{t.Fatal(e)}
	if got,e:=mediaFolderPath("Series");e!=nil||got!=filepath.Join(library,"Series"){t.Fatal(got,e)}
	if got,e:=mediaFolderPath("Series/Season 1");e!=nil||got!=folder{t.Fatal(got,e)}
	if e:=os.MkdirAll(filepath.Join(library,"Empty"),0700);e!=nil{t.Fatal(e)}
	if e:=os.Symlink(folder,filepath.Join(library,"Link"));e!=nil{t.Fatal(e)}
	if got,e:=mediaFolderPath("Empty");e!=nil||got!=filepath.Join(library,"Empty"){t.Fatal(got,e)}
	for _,p:=range []string{"",".","..","/tmp","Link","Series/Season 1/Episode 1.mkv"}{
		if _,e:=mediaFolderPath(p);e==nil{t.Fatalf("accepted unsafe or nonmedia folder %q",p)}
	}
}

func TestProgressActionsDuringUpdateLock(t *testing.T) {
	t.Setenv("FH_TEST_HOME",t.TempDir())
	initPaths()
	rel:="Сериалы/Сериал/Сезон 1/Серия 02.mp4"
	file:=filepath.Join(library,rel)
	if e:=os.MkdirAll(filepath.Dir(file),0700);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(file,[]byte("video"),0600);e!=nil{t.Fatal(e)}
	u,close,e:=serve()
	if e!=nil{t.Fatal(e)}
	defer close()
	release,e:=lock("update-apply",true)
	if e!=nil{t.Fatal(e)}
	defer release()
	call:=func(action string,pr Progress,on bool) Progress{
		body,e:=json.Marshal(map[string]any{"action":action,"path":rel,"progress":pr,"on":on})
		if e!=nil{t.Fatal(e)}
		req,e:=http.NewRequest("POST",u+"api/action",strings.NewReader(string(body)))
		if e!=nil{t.Fatal(e)}
		req.Header.Set("X-Family-Hub","1")
		resp,e:=http.DefaultClient.Do(req)
		if e!=nil{t.Fatal(e)}
		defer resp.Body.Close()
		var result struct{OK bool `json:"ok"`; Progress Progress `json:"progress"`; Message string `json:"message"`}
		if e=json.NewDecoder(resp.Body).Decode(&result);e!=nil||!result.OK{t.Fatal(result,e)}
		return result.Progress
	}
	p:=call("progress-playback",Progress{Position:1080,Duration:3600},false)
	if p.Done||p.Position!=1080{t.Fatal(p)}
	m:=movies()
	if len(m)!=1||m[0].Progress.Position!=1080||m[0].Progress.Done{t.Fatal(m)}
	p=call("progress-mark",Progress{},true)
	if !p.Done||p.Position!=3600{t.Fatal(p)}
	p=call("progress-playback",Progress{Position:1200,Duration:3600},false)
	if !p.Done{t.Fatal("checkpoint erased manual watched mark")}
	m=movies()
	if len(m)!=1||!m[0].Progress.Done||m[0].Path!=rel{t.Fatal(m)}
	p=call("progress-mark",Progress{},false)
	if p.Done||p.Position!=0{t.Fatal(p)}
	// Closing and reopening the application reads the durable state.
	if got:=progressMap()[rel];got.Done||got.Position!=0{t.Fatal(got)}
	p=call("progress-playback",Progress{Position:1500,Duration:3600},false)
	if got:=progressMap()[rel];got.Position!=1500||got.Done{t.Fatal(got)}
}

func TestThumbnailRejectsUnsafePaths(t *testing.T){
	t.Setenv("FH_TEST_HOME",t.TempDir())
	initPaths()
	u,close,e:=serve()
	if e!=nil{t.Fatal(e)}
	defer close()
	for _,path:=range []string{"../outside.mp4","missing.mp4","notes.txt"}{
		resp,e:=http.Get(u+"thumbnail?path="+path)
		if e!=nil{t.Fatal(e)}
		resp.Body.Close()
		if resp.StatusCode!=404{t.Fatalf("%s: %d",path,resp.StatusCode)}
	}
}

func TestLibraryFoldersAndResumeAtFifteenMinutes(t *testing.T) {
	t.Setenv("FH_TEST_HOME",t.TempDir())
	initPaths()
	for _,p:=range []string{"Во все тяжкие/Сезон 1","Во все тяжкие/Сезон 2","Пустая папка",".скрытая"} {
		if e:=os.MkdirAll(filepath.Join(library,p),0700);e!=nil{t.Fatal(e)}
	}
	rel:="Во все тяжкие/Сезон 1/Серия 02.mp4"
	if e:=os.WriteFile(filepath.Join(library,rel),[]byte("video"),0600);e!=nil{t.Fatal(e)}
	folders:=libraryFolders()
	if len(folders)!=4||strings.Join(folders,"|")!="Во все тяжкие|Во все тяжкие/Сезон 1|Во все тяжкие/Сезон 2|Пустая папка"{t.Fatal(folders)}
	if p,e:=storeProgress(rel,Progress{Position:900,Duration:2700},"progress-playback",true);e!=nil||p.Position!=900||p.Done{t.Fatal(p,e)}
	if p,e:=storeProgress(rel,Progress{},"progress-playback",false);e!=nil||p.Position!=900||p.Duration!=2700{t.Fatal(p,e)}
	u,close,e:=serve()
	if e!=nil{t.Fatal(e)}
	defer close()
	req,e:=http.NewRequest("GET",u+"api/progress",nil)
	if e!=nil{t.Fatal(e)}
	q:=req.URL.Query()
	q.Set("path",rel)
	req.URL.RawQuery=q.Encode()
	resp,e:=http.DefaultClient.Do(req)
	if e!=nil{t.Fatal(e)}
	defer resp.Body.Close()
	var result struct{OK bool `json:"ok"`;Progress Progress `json:"progress"`}
	if e=json.NewDecoder(resp.Body).Decode(&result);e!=nil||!result.OK||result.Progress.Position!=900{t.Fatal(result,e)}
	if p,e:=storeProgress(rel,Progress{},"progress-mark",true);e!=nil||!p.Done{t.Fatal(p,e)}
	if list:=movies();len(list)!=1||!list[0].Progress.Done{t.Fatal(list)}
	if p,e:=storeProgress(rel,Progress{},"progress-mark",false);e!=nil||p.Done||p.Position!=0{t.Fatal(p,e)}
	if _,e:=storeProgress(rel,Progress{Position:900},"progress-playback",true);e!=nil{t.Fatal(e)}
	if p,e:=storeProgress(rel,Progress{Position:0},"progress-playback",true);e!=nil||p.Position!=0{t.Fatal(p,e)}
}
func TestProgressCorruptionDoesNotEraseHistory(t *testing.T) {
	t.Setenv("FH_TEST_HOME",t.TempDir())
	initPaths()
	path:=filepath.Join(base,"progress.json")
	if e:=os.WriteFile(path,[]byte("broken json"),0600);e!=nil{t.Fatal(e)}
	if _,e:=storeProgress("film.mp4",Progress{Position:900},"progress-playback",true);e==nil{t.Fatal("corrupt history silently overwritten")}
	b,e:=os.ReadFile(path)
	if e!=nil||string(b)!="broken json"{t.Fatal(string(b),e)}
}

func TestNewSeasonDownloadsDespiteLegacyConflict(t *testing.T) {
	t.Setenv("FH_TEST_HOME",t.TempDir())
	initPaths()
	if e:=os.MkdirAll(filepath.Dir(rclone()),0700);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(conf(),[]byte("mock"),0600);e!=nil{t.Fatal(e)}
	// Simulate an unresolved legacy-library conflict, then add a second season.
	if e:=os.MkdirAll(legacyLibrary,0700);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(filepath.Join(legacyLibrary,"Old.mp4"),[]byte("old"),0600);e!=nil{t.Fatal(e)}
	if e:=os.MkdirAll(filepath.Join(library,"Old"),0700);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(filepath.Join(library,"Old","Old.mp4"),[]byte("local"),0600);e!=nil{t.Fatal(e)}
	script:=`#!/bin/sh
shift 2
case "$1" in
lsjson) printf '%s' '[{"Path":"Series/Season 2/Episode 01.mp4","ID":"new-season","Size":3,"Hashes":{"MD5":"900150983cd24fb0d6963f7d28e17f72"}}]' ;;
copyto) printf 'abc' > "$3" ;;
*) exit 1 ;;
esac
`
	if e:=os.WriteFile(rclone(),[]byte(script),0700);e!=nil{t.Fatal(e)}
	if e:=worker();e!=nil{t.Fatal(e)}
	b,e:=os.ReadFile(filepath.Join(library,"Series","Season 2","Episode 01.mp4"))
	if e!=nil||string(b)!="abc"{t.Fatal(e,string(b))}
	s:=statusNow()
	if s.State!="idle"||s.Current!=1||s.Total!=1||!strings.Contains(s.Message,"Скачано: 1"){t.Fatal(s)}
	b,e=os.ReadFile(filepath.Join(legacyLibrary,"Old.mp4"))
	if e!=nil||string(b)!="old"{t.Fatal("old movie must survive",e)}
}
func TestDriveFailureDiagnostics(t *testing.T) {
	for _,c:=range []struct{input,want string}{
		{"invalid_grant","повторная авторизация"},
		{"403 Forbidden","доступ"},
		{"rate_limit_exceeded","квота"},
		{"connection timeout","интернету"},
	}{
		if got:=driveFailure("Загрузка",c.input).Error();!strings.Contains(got,c.want){t.Fatal(got)}
	}
}
