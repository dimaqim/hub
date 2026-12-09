package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var thumbnailMu sync.Mutex
var thumbnailFailed = map[string]bool{}

// Only one local frame decoder runs at a time. Cached frames never leave this Mac.
func serveThumbnail(w http.ResponseWriter,r *http.Request) {
	rel := r.URL.Query().Get("path")
	p,e := safePath(rel)
	if e != nil || !video[strings.ToLower(filepath.Ext(rel))] { http.NotFound(w,r);return }
	fi,e := os.Lstat(p)
	if e != nil || !fi.Mode().IsRegular() { http.NotFound(w,r);return }
	sum:=sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d",rel,fi.Size(),fi.ModTime().UnixNano())))
	key:=hex.EncodeToString(sum[:])
	dir:=filepath.Join(base,"thumbnails")
	file:=filepath.Join(dir,key+".jpg")
	thumbnailMu.Lock()
	defer thumbnailMu.Unlock()
	if r.Context().Err()!=nil { return }
	if thumbnailFailed[key] { http.NotFound(w,r);return }
	b,e:=os.ReadFile(file)
	if e!=nil {
		b,e=desktopHelper("thumbnail",p)
		if e!=nil || len(b)>1<<20 || len(b)==0 { thumbnailFailed[key]=true;http.NotFound(w,r);return }
		cfg,e:=jpeg.DecodeConfig(bytes.NewReader(b))
		if e!=nil || cfg.Width<1 || cfg.Height<1 || cfg.Width>640 || cfg.Height>640 { thumbnailFailed[key]=true;http.NotFound(w,r);return }
		if os.MkdirAll(dir,0700)==nil {
			_ = os.WriteFile(file,b,0600)
		}
	}
	w.Header().Set("Content-Type","image/jpeg")
	w.Header().Set("Cache-Control","private, max-age=86400")
	w.Write(b)
}
