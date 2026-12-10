package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

type USBVolume struct {
	ID string `json:"id"`
	Path string `json:"path"`
	Name string `json:"name"`
	UUID string `json:"uuid"`
	Format string `json:"format"`
	ReadOnly bool `json:"readonly"`
	Key string `json:"key"`
	Free uint64 `json:"free"`
	Total uint64 `json:"total"`
	root os.FileInfo
}
type USBEntry struct {
	Path string `json:"path"`
	Folder bool `json:"folder"`
	Size int64 `json:"size"`
}
type USBStatus struct {
	State string `json:"state"`
	Message string `json:"message"`
	Key string `json:"key"`
	Name string `json:"name"`
	File string `json:"file"`
	Done int `json:"done"`
	Total int `json:"total"`
	Bytes int64 `json:"bytes"`
	TotalBytes int64 `json:"totalBytes"`
	Skipped int `json:"skipped"`
	CanRemove bool `json:"canRemove"`
}
type usbManager struct {
	mu sync.Mutex
	status USBStatus
}
func (m *usbManager) snapshot() USBStatus {
	m.mu.Lock();defer m.mu.Unlock()
	return m.status
}
func (m *usbManager) set(s USBStatus) {
	m.mu.Lock();m.status=s;m.mu.Unlock()
}
func (m *usbManager) busy() bool {
	s:=m.snapshot().State
	return s=="copying"||s=="ejecting"
}
var usbDiskID=regexp.MustCompile(`^disk[0-9]+(s[0-9]+)*$`)
func deviceNumber(fi os.FileInfo) (uint64,bool) {
	if fi==nil{return 0,false}
	st,ok:=fi.Sys().(*syscall.Stat_t)
	if !ok{return 0,false}
	return uint64(st.Dev),true
}
func usbVolumes() ([]USBVolume,error) {
	out:=[]USBVolume{}
	if runtime.GOOS!="darwin"{return out,nil}
	b,e:=desktopHelper("volumes")
	if e!=nil{return out,e}
	var raw []USBVolume
	if e=json.Unmarshal(b,&raw);e!=nil{return out,e}
	parent,e:=os.Stat("/Volumes")
	if e!=nil{return out,e}
	parentDev,ok:=deviceNumber(parent)
	if !ok{return out,errors.New("Не удалось определить диски")}
	for _,v:=range raw {
		if !usbDiskID.MatchString(v.ID)||filepath.Dir(v.Path)!="/Volumes"||filepath.Clean(v.Path)!=v.Path{continue}
		fi,e:=os.Lstat(v.Path)
		if e!=nil||!fi.IsDir()||fi.Mode()&os.ModeSymlink!=0{continue}
		dev,ok:=deviceNumber(fi)
		if !ok||dev==parentDev{continue} // Never write into a bare /Volumes directory.
		var fs syscall.Statfs_t
		if syscall.Statfs(v.Path,&fs)!=nil{continue}
		v.Free=uint64(fs.Bavail)*uint64(fs.Bsize)
		v.Total=uint64(fs.Blocks)*uint64(fs.Bsize)
		sum:=sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%d",v.ID,v.UUID,v.Path,dev)))
		v.Key=hex.EncodeToString(sum[:])
		v.root=fi
		out=append(out,v)
	}
	sort.Slice(out,func(i,j int)bool{return out[i].Name<out[j].Name})
	return out,nil
}
func usbFind(key string)(USBVolume,error){
	volumes,e:=usbVolumes()
	if e!=nil{return USBVolume{},e}
	for _,v:=range volumes{if v.Key==key{return v,nil}}
	return USBVolume{},errors.New("Флешка не найдена. Подключите её снова.")
}
func checkUSBMount(v USBVolume) error {
	fi,e:=os.Lstat(v.Path)
	if e!=nil||!fi.IsDir()||fi.Mode()&os.ModeSymlink!=0||v.root==nil||!os.SameFile(fi,v.root){
		return errors.New("Флешка отключена или заменена. Копирование остановлено.")
	}
	return nil
}
func usbSameDevice(v USBVolume,fi os.FileInfo)bool {
	a,ok:=deviceNumber(v.root);b,ok2:=deviceNumber(fi)
	return ok&&ok2&&a==b
}
func usbEntries(v USBVolume)([]USBEntry,bool,error) {
	out:=[]USBEntry{}
	if e:=checkUSBMount(v);e!=nil{return out,false,e}
	truncated:=false
	e:=filepath.WalkDir(v.Path,func(p string,d os.DirEntry,e error)error{
		if e!=nil{return nil}
		if p==v.Path{return nil}
		if strings.HasPrefix(d.Name(),".")||d.Type()&os.ModeSymlink!=0{
			if d.IsDir(){return filepath.SkipDir};return nil
		}
		if len(out)>=600{truncated=true;return filepath.SkipAll}
		fi,e:=d.Info()
		if e!=nil||!usbSameDevice(v,fi){if d.IsDir(){return filepath.SkipDir};return nil}
		rel,e:=filepath.Rel(v.Path,p)
		if e!=nil{return e}
		out=append(out,USBEntry{filepath.ToSlash(rel),d.IsDir(),fi.Size()})
		return nil
	})
	if e==nil{e=checkUSBMount(v)}
	return out,truncated,e
}
type usbSource struct{
	rel,path string
	info os.FileInfo
}
func usbSources(paths []string)([]usbSource,int64,error){
	if len(paths)==0||len(paths)>3000{return nil,0,errors.New("Выберите от 1 до 3000 фильмов")}
	items:=[]usbSource{};seen:=map[string]bool{};var total int64
	for _,rel:=range paths{
		if seen[rel]{continue};seen[rel]=true
		p,e:=safePath(rel)
		if e!=nil||!video[strings.ToLower(filepath.Ext(rel))]{return nil,0,errors.New("Недопустимый файл: "+rel)}
		fi,e:=os.Lstat(p)
		if e!=nil||!fi.Mode().IsRegular(){return nil,0,errors.New("Фильм не найден: "+rel)}
		if fi.Size()<0||total>1<<62-fi.Size(){return nil,0,errors.New("Слишком большой объём")}
		total+=fi.Size();items=append(items,usbSource{rel,p,fi})
	}
	sort.Slice(items,func(i,j int)bool{return items[i].rel<items[j].rel})
	return items,total,nil
}
// Every destination component must remain on the selected volume. Do not
// follow symlinks, nested mount points, hidden paths or arbitrary destinations.
func usbDestination(v USBVolume,rel string,create bool)(string,error){
	if e:=checkUSBMount(v);e!=nil{return "",e}
	parts:=strings.Split(rel,"/")
	for _,part:=range parts{
		if part==""||part=="."||part==".."||strings.HasPrefix(part,".familyhub-")||strings.HasPrefix(part,".hub-copy-")||strings.ContainsAny(part,"\\\x00"){
			return "",errors.New("Недопустимый путь на флешке")
		}
	}
	p:=v.Path
	for i,part:=range parts{
		p=filepath.Join(p,part)
		fi,e:=os.Lstat(p)
		last:=i==len(parts)-1
		if os.IsNotExist(e){
			if last||!create{
				if !create{return filepath.Join(v.Path,filepath.FromSlash(rel)),nil}
				return p,nil
			}
			if e=checkUSBMount(v);e!=nil{return "",e}
			if e=os.Mkdir(p,0755);e!=nil&&!os.IsExist(e){return "",e}
			fi,e=os.Lstat(p)
		}
		if e!=nil{return "",e}
		if fi.Mode()&os.ModeSymlink!=0||!usbSameDevice(v,fi){return "",errors.New("Недопустимая папка на флешке")}
		if !last&&!fi.IsDir(){return "",errors.New("На флешке уже есть файл с именем папки: "+part)}
		if last&&!fi.Mode().IsRegular(){return "",errors.New("На флешке уже есть папка с именем файла: "+part)}
	}
	return p,nil
}
func usbFileHash(path string)([]byte,error){
	f,e:=os.Open(path)
	if e!=nil{return nil,e}
	defer f.Close()
	h:=sha256.New()
	if _,e=io.Copy(h,f);e!=nil{return nil,e}
	return h.Sum(nil),nil
}
type usbCountingWriter struct{w io.Writer;on func(int64)}
func (w usbCountingWriter) Write(b []byte)(int,error){
	n,e:=w.w.Write(b);if n>0{w.on(int64(n))};return n,e
}
// Copy to a hidden temporary file on the same filesystem, flush and close
// before publishing. The original source is only ever opened read-only.
func usbCopyFile(v USBVolume,item usbSource,publish func(string,string)error,progress func(int64))(bool,error){
	dest,e:=usbDestination(v,item.rel,true)
	if e!=nil{return false,e}
	if existing,e:=os.Lstat(dest);e==nil{
		if existing.Size()!=item.info.Size(){return false,errors.New("На флешке уже есть другой файл: "+item.rel)}
		a,e:=usbFileHash(item.path);if e!=nil{return false,e}
		b,e:=usbFileHash(dest);if e!=nil{return false,e}
		if !bytes.Equal(a,b){return false,errors.New("На флешке уже есть другой файл: "+item.rel)}
		progress(item.info.Size());return true,nil
	}else if !os.IsNotExist(e){return false,e}
	src,e:=os.Open(item.path)
	if e!=nil{return false,e}
	defer src.Close()
	si,e:=src.Stat()
	if e!=nil||!os.SameFile(si,item.info)||!si.Mode().IsRegular(){return false,errors.New("Исходный фильм изменился")}
	if e=checkUSBMount(v);e!=nil{return false,e}
	tmp,e:=os.CreateTemp(filepath.Dir(dest),".hub-copy-")
	if e!=nil{return false,e}
	name:=tmp.Name();ti,te:=tmp.Stat()
	defer func(){
		tmp.Close()
		if checkUSBMount(v)==nil&&ti!=nil{
			if current,err:=os.Lstat(name);err==nil&&os.SameFile(current,ti){_ = os.Remove(name)}
		}
	}()
	if te!=nil||!usbSameDevice(v,ti){return false,errors.New("Флешка отключена")}
	n,e:=io.CopyBuffer(usbCountingWriter{tmp,progress},src,make([]byte,1024*1024))
	if e!=nil{return false,e}
	if n!=item.info.Size(){return false,errors.New("Размер исходного фильма изменился")}
	if e=tmp.Sync();e!=nil{return false,e}
	if e=tmp.Close();e!=nil{return false,e}
	if e=checkUSBMount(v);e!=nil{return false,e}
	if _,e=usbDestination(v,item.rel,false);e!=nil{return false,e}
	currentTemp,e:=os.Lstat(name)
	if e!=nil||!os.SameFile(currentTemp,ti)||currentTemp.Size()!=n||!usbSameDevice(v,currentTemp){return false,errors.New("Файл на флешке изменился до завершения записи")}
	if e=publish(name,dest);e!=nil{return false,e}
	if e=checkUSBMount(v);e!=nil{return false,e}
	fi,e:=os.Lstat(dest)
	if e!=nil||!fi.Mode().IsRegular()||fi.Size()!=n||!usbSameDevice(v,fi){return false,errors.New("Не удалось проверить скопированный файл")}
	return false,nil
}
func usbPreflight(v USBVolume,items []usbSource) error {
	if v.ReadOnly{return errors.New("Флешка доступна только для чтения. Используйте флешку с записью; Hub не форматирует диски.")}
	var need uint64
	for _,item:=range items{
		dest,e:=usbDestination(v,item.rel,false)
		if e!=nil{return e}
		if fi,e:=os.Lstat(dest);e==nil{
			if fi.Size()!=item.info.Size(){return errors.New("На флешке уже есть другой файл: "+item.rel)}
			continue
		}else if !os.IsNotExist(e){return e}
		format:=strings.ToLower(v.Format)
		if (strings.Contains(format,"msdos")||strings.Contains(format,"fat32")||format=="fat")&&item.info.Size()>4294967295{
			return errors.New("Файл больше 4 ГБ, а флешка FAT32: "+item.rel+". Нужна флешка exFAT или другой совместимый формат.")
		}
		need+=uint64(item.info.Size())
	}
	if need>v.Free{return errors.New("На флешке недостаточно свободного места")}
	return nil
}
func usbEjectVolume(v USBVolume)error{
	if e:=checkUSBMount(v);e!=nil{return e}
	fresh,e:=usbFind(v.Key)
	if e!=nil{return e}
	if !os.SameFile(v.root,fresh.root){return errors.New("Флешка была заменена")}
	ctx,cancel:=context.WithTimeout(context.Background(),45*time.Second);defer cancel()
	// No force, no format, no destructive command. macOS flushes and unmounts.
	c:=exec.CommandContext(ctx,"/usr/sbin/diskutil","eject",fresh.ID)
	if e=c.Run();e!=nil{return errors.New("macOS не смогла извлечь флешку. Закройте файлы на флешке и повторите.")}
	if checkUSBMount(v)==nil{return errors.New("Флешка ещё подключена. Повторите извлечение.")}
	return nil
}
func (m *usbManager) start(key string,paths []string,ejectOnly bool)error{
	if m.busy(){return errors.New("Дождитесь окончания копирования")}
	v,e:=usbFind(key)
	if e!=nil{return e}
	// Reuse the worker lock: no concurrent library deletion, download or
	// app-bundle update can interrupt a running USB transfer.
	release,e:=lock("worker",true)
	if e!=nil{return errors.New("Дождитесь окончания загрузки фильмов и повторите")}
	var items []usbSource;var total int64
	if !ejectOnly{
		items,total,e=usbSources(paths)
		if e==nil{e=usbPreflight(v,items)}
		if e!=nil{release();return e}
	}
	s:=USBStatus{State:"copying",Message:"Копируем фильмы… Не вынимайте флешку.",Key:v.Key,Name:v.Name,Total:len(items),TotalBytes:total}
	if ejectOnly{s.State="ejecting";s.Message="Безопасно извлекаем флешку…"}
	m.set(s)
	go func(){
		defer release()
		last:=time.Time{}
		for _,item:=range items{
			s.File=item.rel;m.set(s)
			skip,e:=usbCopyFile(v,item,func(a,b string)error{_,e:=desktopHelper("publish",a,b);return e},func(n int64){s.Bytes+=n;if time.Since(last)>200*time.Millisecond{m.set(s);last=time.Now()}})
			if e!=nil{s.State="error";s.Message=fmt.Sprintf("Копирование остановлено. Готовых файлов: %d из %d. %s",s.Done,s.Total,e.Error());m.set(s);return}
			s.Done++;if skip{s.Skipped++};m.set(s)
		}
		s.State="ejecting";s.File="";s.Message="Записываем данные и безопасно извлекаем флешку…";m.set(s)
		if e:=usbEjectVolume(v);e!=nil{
			s.State="error";s.Message=e.Error()
			if !ejectOnly{s.Message="Фильмы скопированы. "+s.Message}
			m.set(s);return
		}
		s.State="done";s.CanRemove=true;s.Message="Готово! Теперь можно вынуть флешку.";m.set(s)
	}()
	return nil
}
