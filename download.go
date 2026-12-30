package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

type DownloadItem struct {
	Path    string `json:"path"`
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

func downloadQueue(ctx context.Context, todo []RemoteFile, counts map[string]int, ledger map[string]Delivery) (completed, failed int, firstFailure string, items []DownloadItem) {
	noteFailure := func(message string) {
		failed++
		if firstFailure == "" {
			firstFailure = message
		}
	}
	items = make([]DownloadItem, len(todo))
	for i, f := range todo {
		items[i] = DownloadItem{Path: f.Path, State: "waiting"}
	}
	snapshot := Status{State: "downloading", Total: len(todo), Items: items}
	for i, f := range todo {
		snapshot.Current = i + 1
		snapshot.File = f.Path
		snapshot.Size = f.Size
		snapshot.Bytes = 0
		snapshot.Speed = 0
		snapshot.Remaining = 0
		report := func(phase string, size, delta int64) {
			snapshot.State = phase
			snapshot.Message = "Скачиваем фильмы и серии"
			snapshot.Bytes = size
			snapshot.Percent = 0
			if f.Size > 0 {
				snapshot.Percent = int(float64(size) * 100 / float64(f.Size))
			}
			if snapshot.Percent > 99 {
				snapshot.Percent = 99
			}
			if delta < 0 {
				delta = 0
			}
			snapshot.Speed = float64(delta) / 2
			snapshot.Remaining = 0
			if snapshot.Speed > 0 {
				snapshot.Remaining = int64(float64(f.Size-size)/snapshot.Speed) + 1
			}
			items[i].State = phase
			stat(snapshot)
		}
		report("downloading", 0, 0)
		rel, _ := localMediaRel(f.Path)
		err := deliverFile(ctx, f, counts[rel] > 1, report)
		if err == nil {
			ledger[keyOf(f)] = Delivery{Path: f.Path, ID: f.ID, Hash: hashOf(f), Size: f.Size, At: time.Now().Format(time.RFC3339)}
			err = write("deliveries.json", ledger)
		}
		if err != nil {
			noteFailure(err.Error())
			items[i].State = "error"
			items[i].Message = err.Error()
		} else {
			completed++
			items[i].State = "done"
		}
		snapshot.State = "downloading"
		snapshot.Message = "Подготавливаем следующий файл…"
		stat(snapshot)
	}
	return
}

// deliverFile publishes a video only after the full size and Drive checksum match.
func deliverFile(ctx context.Context, f RemoteFile, collision bool, report func(string, int64, int64)) error {
	rel, er := localMediaRel(f.Path)
	if er != nil || collision {
		return errors.New("Совпадающие или недопустимые имена: " + f.Path)
	}
	target, e := safePath(rel)
	if e != nil {
		return errors.New("Не удалось сохранить файл. Проверьте место на диске и права доступа.")
	}
	h := hashOf(f)
	if h == "" {
		return errors.New("Google Drive не предоставил MD5 для " + f.Path)
	}
	if fileExists(target) {
		fi, _ := os.Stat(target)
		if fi == nil || fi.Size() != f.Size {
			return errors.New("Локальный файл с таким именем имеет другой размер: " + f.Path)
		}
		report("verifying", f.Size, 0)
		got, e := digest(target)
		if e != nil || got != h {
			return errors.New("Локальный файл отличается от Google Drive: " + f.Path)
		}
	} else {
		if space() < uint64(f.Size)+500*1024*1024 {
			return errors.New("Недостаточно места для: " + f.Path)
		}
		if e = os.MkdirAll(filepath.Dir(target), 0755); e != nil {
			return errors.New("Не удалось сохранить файл. Проверьте место на диске и права доступа.")
		}
		tmp, e := os.CreateTemp(filepath.Dir(target), ".familyhub-part-")
		if e != nil {
			return errors.New("Не удалось сохранить файл. Проверьте место на диске и права доступа.")
		}
		name := tmp.Name()
		tmp.Close()
		os.Remove(name)
		report("downloading", 0, 0)
		c := cmd(ctx, "copyto", "family:"+f.Path, name, "--checksum", "--inplace", "--transfers", "1", "--checkers", "2", "--retries", "3", "--low-level-retries", "5", "--multi-thread-streams", "0", "--contimeout", "15s", "--timeout", "60s")
		var copyErr bytes.Buffer
		c.Stderr = &copyErr
		if e = c.Start(); e != nil {
			os.Remove(name)
			return errors.New("Не удалось запустить загрузку: " + f.Path)
		}
		done := make(chan error, 1)
		go func() { done <- c.Wait() }()
		previousBytes := int64(0)
		t := time.NewTicker(2 * time.Second)
		run := true
		for run {
			select {
			case e = <-done:
				run = false
			case <-t.C:
				if fi, er := os.Stat(name); er == nil && f.Size > 0 {
					report("downloading", fi.Size(), fi.Size()-previousBytes)
					previousBytes = fi.Size()
				}
			}
		}
		t.Stop()
		if e != nil {
			os.Remove(name)
			return driveFailure("Не удалось скачать "+f.Path, copyErr.String())
		}
		fi, er := os.Stat(name)
		if er != nil || fi.Size() != f.Size {
			os.Remove(name)
			return errors.New("Не удалось сохранить файл. Проверьте место на диске и права доступа.")
		}
		report("verifying", f.Size, 0)
		got, er := digest(name)
		if er != nil || got != h {
			os.Remove(name)
			return errors.New("Проверка целостности не пройдена: " + f.Path + ". Повторите загрузку.")
		}
		if _, er = os.Lstat(target); !os.IsNotExist(er) {
			os.Remove(name)
			return errors.New("Не удалось сохранить файл. Проверьте место на диске и права доступа.")
		}
		if e = os.Link(name, target); e != nil {
			os.Remove(name)
			return errors.New("Не удалось сохранить файл. Проверьте место на диске и права доступа.")
		}
		os.Remove(name)
	}
	return nil
}
