package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalMediaLayout(t *testing.T) {
	cases := map[string]string{
		"KitKat.mp4":"KitKat/KitKat.mp4",
		"Фильмы/Кино.mkv":"Фильмы/Кино/Кино.mkv",
		"Сериалы/Во все тяжкие/Сезон 1/Серия 01.mkv":"Сериалы/Во все тяжкие/Сезон 1/Серия 01.mkv",
		"Мой фильм/Мой фильм.mp4":"Мой фильм/Мой фильм.mp4",
	}
	for from,want := range cases {
		got,e := localMediaRel(from)
		if e != nil || got != want { t.Fatalf("%q: got %q, err=%v",from,got,e) }
	}
	for _,s := range []string{"../film.mp4","/film.mp4","a/../film.mp4","a//film.mp4","a\\film.mp4",".familyhub-part-a.mp4"} {
		if _,e := localMediaRel(s); e == nil { t.Fatalf("accepted unsafe path %q",s) }
	}
}

func TestMigrateLegacyLibrary(t *testing.T) {
	t.Setenv("FH_TEST_HOME",t.TempDir())
	initPaths()
	if e := os.MkdirAll(legacyLibrary,0700); e != nil { t.Fatal(e) }
	old := filepath.Join(legacyLibrary,"Кино.mp4")
	if e := os.WriteFile(old,[]byte("test film"),0600); e != nil { t.Fatal(e) }
	if e := saveProgress("Кино.mp4",Progress{Position:14,Duration:90}); e != nil { t.Fatal(e) }
	ledger := map[string]Delivery{"remote":{Path:"Кино.mp4",ID:"test",Size:9}}
	if e := write("deliveries.json",ledger); e != nil { t.Fatal(e) }
	if e := migrateLegacyLibrary(); e != nil { t.Fatal(e) }
	target := filepath.Join(library,"Кино","Кино.mp4")
	b,e := os.ReadFile(target)
	if e != nil || string(b)!="test film" { t.Fatal(string(b),e) }
	if _,e := os.Stat(old); !os.IsNotExist(e) { t.Fatal("old file not moved",e) }
	if got := progressMap()["Кино/Кино.mp4"]; got.Position!=14 { t.Fatal(got) }
	var saved map[string]Delivery
	if e := read("deliveries.json",&saved); e != nil || saved["remote"].ID!="test" { t.Fatal(e,saved) }
	if e := migrateLegacyLibrary(); e != nil { t.Fatal("repeat migration",e) }
}

func TestMigrationCollisionPreservesOriginal(t *testing.T) {
	t.Setenv("FH_TEST_HOME",t.TempDir())
	initPaths()
	os.MkdirAll(legacyLibrary,0700)
	old:=filepath.Join(legacyLibrary,"a.mp4")
	target:=filepath.Join(library,"a","a.mp4")
	os.MkdirAll(filepath.Dir(target),0700)
	os.WriteFile(old,[]byte("original"),0600)
	os.WriteFile(target,[]byte("different"),0600)
	if e:=migrateLegacyLibrary(); e==nil { t.Fatal("expected collision") }
	a,_:=os.ReadFile(old)
	b,_:=os.ReadFile(target)
	if string(a)!="original"||string(b)!="different" { t.Fatal("collision destroyed files") }
}
