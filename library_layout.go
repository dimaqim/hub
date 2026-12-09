package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Keep the original file name and existing Drive hierarchy. Single videos at
// the root or directly inside a category get their own title directory.
func localMediaRel(rel string) (string,error) {
	if rel == "" || filepath.IsAbs(rel) || strings.ContainsAny(rel,"\\\x00") {
		return "",errors.New("Недопустимый путь")
	}
	parts := strings.Split(rel,"/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.HasPrefix(p,".familyhub-") {
			return "",errors.New("Недопустимый путь")
		}
	}
	file := parts[len(parts)-1]
	ext := filepath.Ext(file)
	title := strings.TrimSuffix(file,ext)
	if title == "" || title == "." || title == ".." { return "",errors.New("Недопустимое название фильма") }
	category := false
	if len(parts)==2 {
		switch strings.ToLower(parts[0]) {
		case "фильмы","мультфильмы","сериалы","movies","films","cartoons","series":
			category=true
		}
	}
	if len(parts)==1 || category {
		return strings.Join(append(append([]string{},parts[:len(parts)-1]...),title,file),"/"),nil
	}
	return rel,nil
}

func checkDirectoryRoot(path string) error {
	fi,e := os.Lstat(path)
	if e != nil { return e }
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 { return errors.New("Папка фильмов не является обычной папкой") }
	return nil
}

// Caller holds the worker lock. Move old files without overwriting anything;
// preserve the delivery journal's remote paths and existing viewing progress.
func migrateLegacyLibrary() error {
	if e := checkDirectoryRoot(library); e != nil { return e }
	if _,e := os.Lstat(legacyLibrary); os.IsNotExist(e) { return nil } else if e != nil { return e }
	if e := checkDirectoryRoot(legacyLibrary); e != nil { return e }
	release,e := lock("progress",false)
	if e != nil { return e }
	defer release()
	progress := progressMap()
	return filepath.WalkDir(legacyLibrary,func(p string,d os.DirEntry,e error) error {
		if e != nil { return e }
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() ||
			strings.HasPrefix(d.Name(),".familyhub-") || !allowed[strings.ToLower(filepath.Ext(p))] { return nil }
		old,e := filepath.Rel(legacyLibrary,p)
		if e != nil { return e }
		rel,e := localMediaRel(filepath.ToSlash(old))
		if e != nil { return e }
		target,e := safePath(rel)
		if e != nil { return e }
		// If a previous run was interrupted between linking and unlinking,
		// the two names point to the exact same inode. Complete that move only.
		if existing, er := os.Lstat(target); er == nil {
			original, er := os.Lstat(p)
			if er == nil && original.Mode().IsRegular() && existing.Mode().IsRegular() && os.SameFile(original,existing) {
				return os.Remove(p)
			}
			return fmt.Errorf("Перенос остановлен: файл %s уже существует. Старый файл сохранён.",rel)
		} else if !os.IsNotExist(er) { return er }
		if e = os.MkdirAll(filepath.Dir(target),0755); e != nil { return e }
		// Record the new progress key before moving. Keep the old key as well,
		// so an interrupted migration never loses the previous position.
		if pr,ok := progress[old]; ok {
			if _,exists := progress[rel]; !exists {
				progress[rel]=pr
				if e = write("progress.json",progress); e != nil { return e }
			}
		}
		// Link then unlink avoids overwriting a file that appears concurrently.
		// Both default folders are on the same home volume. On failure keep old.
		if e = os.Link(p,target); e != nil { return e }
		if e = os.Remove(p); e != nil {
			_ = os.Remove(target)
			return e
		}
		return nil
	})
}

func migrateAtStartup() {
	if u,e := lock("worker",true); e == nil {
		defer u()
		if e = migrateLegacyLibrary(); e != nil {
			stat(Status{State:"error",Message:"Не удалось перенести старые фильмы: "+e.Error()})
		}
	}
}
