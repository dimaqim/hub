package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mockUSB(t *testing.T) USBVolume {
	t.Helper()
	root:=t.TempDir()
	fi,e:=os.Stat(root)
	if e!=nil{t.Fatal(e)}
	return USBVolume{Path:root,Name:"TEST USB",Format:"exfat",Free:1<<40,root:fi}
}
func testUSBPublish(a,b string)error{
	if e:=os.Link(a,b);e!=nil{return e}
	return os.Remove(a)
}
func TestUSBPreservesFoldersAndOriginals(t *testing.T){
	t.Setenv("FH_TEST_HOME",t.TempDir());initPaths()
	v:=mockUSB(t)
	paths:=[]string{"Сериал/Сезон 1/Серия 02.mp4","Фильм/Фильм.mkv"}
	for _,rel:=range paths{
		p:=filepath.Join(library,rel)
		if e:=os.MkdirAll(filepath.Dir(p),0700);e!=nil{t.Fatal(e)}
		if e:=os.WriteFile(p,[]byte("original "+rel),0600);e!=nil{t.Fatal(e)}
	}
	items,total,e:=usbSources(append(paths,paths[0]))
	if e!=nil||len(items)!=2||total<=0{t.Fatal(items,total,e)}
	if e=usbPreflight(v,items);e!=nil{t.Fatal(e)}
	var count int64
	for _,item:=range items{
		skip,e:=usbCopyFile(v,item,testUSBPublish,func(n int64){count+=n})
		if e!=nil||skip{t.Fatal(skip,e)}
		src,e:=os.ReadFile(item.path);if e!=nil{t.Fatal(e)}
		dst,e:=os.ReadFile(filepath.Join(v.Path,item.rel));if e!=nil||string(src)!=string(dst){t.Fatal(e,string(dst))}
		skip,e=usbCopyFile(v,item,testUSBPublish,func(int64){})
		if e!=nil||!skip{t.Fatal("duplicate not skipped",skip,e)}
	}
	if count!=total{t.Fatal(count,total)}
	dest:=filepath.Join(v.Path,items[0].rel)
	if e=os.WriteFile(dest,[]byte(strings.Repeat("x",int(items[0].info.Size()))),0600);e!=nil{t.Fatal(e)}
	if _,e=usbCopyFile(v,items[0],testUSBPublish,func(int64){});e==nil{t.Fatal("different existing file overwritten")}
	got,e:=os.ReadFile(dest);if e!=nil||string(got)!=strings.Repeat("x",int(items[0].info.Size())){t.Fatal("existing file modified",e)}
	entries,_,e:=usbEntries(v);if e!=nil||len(entries)<4{t.Fatal(entries,e)}
}
func TestUSBFailureNeverPublishesPartialFile(t *testing.T){
	t.Setenv("FH_TEST_HOME",t.TempDir());initPaths()
	v:=mockUSB(t)
	rel:="film.mp4"
	if e:=os.WriteFile(filepath.Join(library,rel),[]byte("movie"),0600);e!=nil{t.Fatal(e)}
	items,_,e:=usbSources([]string{rel});if e!=nil{t.Fatal(e)}
	if _,e=usbCopyFile(v,items[0],func(a,b string)error{return errors.New("simulated publish failure")},func(int64){});e==nil{t.Fatal("expected failure")}
	if _,e=os.Stat(filepath.Join(v.Path,rel));!os.IsNotExist(e){t.Fatal("partial file became visible")}
	list,e:=os.ReadDir(v.Path);if e!=nil||len(list)!=0{t.Fatal(list,e)}
	if _,e=os.Stat(items[0].path);e!=nil{t.Fatal("original lost",e)}
}
func TestUSBRejectsUnsafeTargetsAndCapacity(t *testing.T){
	t.Setenv("FH_TEST_HOME",t.TempDir());initPaths()
	v:=mockUSB(t)
	if e:=os.WriteFile(filepath.Join(library,"film.mp4"),[]byte("movie"),0600);e!=nil{t.Fatal(e)}
	items,_,e:=usbSources([]string{"film.mp4"});if e!=nil{t.Fatal(e)}
	for _,p:=range []string{"../film.mp4","a/../film.mp4","/film.mp4",".hub-copy-test/film.mp4"}{
		if _,e=usbDestination(v,p,false);e==nil{t.Fatal("accepted unsafe path",p)}
	}
	if e=os.Symlink(library,filepath.Join(v.Path,"link"));e!=nil{t.Fatal(e)}
	if _,e=usbDestination(v,"link/film.mp4",true);e==nil{t.Fatal("accepted symlink")}
	v.Free=1;if e=usbPreflight(v,items);e==nil{t.Fatal("ignored insufficient space")}
	v.Free=1<<40;v.ReadOnly=true;if e=usbPreflight(v,items);e==nil{t.Fatal("ignored readonly")}
	v.ReadOnly=false
	large:=filepath.Join(library,"large.mp4")
	f,e:=os.Create(large);if e!=nil{t.Fatal(e)}
	if e=f.Truncate(1<<32);e!=nil{f.Close();t.Fatal(e)};f.Close()
	big,_,e:=usbSources([]string{"large.mp4"});if e!=nil{t.Fatal(e)}
	v.Format="msdos";if e=usbPreflight(v,big);e==nil||!strings.Contains(e.Error(),"4 ГБ"){t.Fatal(e)}
	v.Format="exfat";if e=usbPreflight(v,big);e!=nil{t.Fatal(e)}
	// Simulate disconnection by replacing the mount directory.
	old:=v.Path+"-old"
	if e=os.Rename(v.Path,old);e!=nil{t.Fatal(e)}
	defer os.RemoveAll(old)
	if e=os.Mkdir(v.Path,0700);e!=nil{t.Fatal(e)}
	if e=checkUSBMount(v);e==nil{t.Fatal("accepted replacement mount")}
}
