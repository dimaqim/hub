package main

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const nativeCheckpointFile = "playback-recovery.json"

type playbackRecovery struct {
	Path string `json:"path"`
	On bool `json:"on"`
	Progress Progress `json:"progress"`
}

// Done is the watched badge. Resume represents the active unfinished viewing,
// including a second viewing of a film already marked watched.
func mergePlaybackCheckpoint(old,p Progress,explicitZero bool)(Progress,error){
	if math.IsNaN(p.Position)||math.IsInf(p.Position,0)||math.IsNaN(p.Duration)||math.IsInf(p.Duration,0)||p.Position<0||p.Duration<0||p.CheckpointAt<=0||p.CheckpointAt>time.Now().Add(5*time.Minute).UnixMilli(){
		return old,errors.New("Некорректная точка просмотра")
	}
	if p.CheckpointAt<=old.CheckpointAt{return old,nil}
	if p.Duration<=0{p.Duration=old.Duration}
	if p.Duration>0&&p.Position>p.Duration{p.Position=p.Duration}
	// A zero reported during loading is not a user seek.
	if p.Position==0&&old.Position>0&&!explicitZero&&!p.Done{return old,nil}
	ended:=p.Done
	p.Done=old.Done||ended
	p.Resume=!ended&&p.Position>0
	p.Updated=p.CheckpointAt/1000
	return p,nil
}

func writePlaybackHistory(m map[string]Progress)error{
	if e:=write("progress.json",m);e!=nil{return e}
	// Flush the directory entry after the atomic rename when supported.
	d,e:=os.Open(base)
	if e==nil{_ = d.Sync();_ = d.Close()}
	return nil
}

// Native WebKit messages are independently persisted before an HTTP request
// can be interrupted. Recover only a newer checkpoint, never overwrite a newer
// manual mark or a deliberately completed viewing with an older snapshot.
func recoverPlaybackCheckpoint()error{
	var r playbackRecovery
	if e:=read(nativeCheckpointFile,&r);e!=nil{
		if os.IsNotExist(e){return nil}
		return nil // An invalid backup never blocks the primary history.
	}
	if r.Path==""||filepath.IsAbs(r.Path)||filepath.Clean(r.Path)!=r.Path||r.Path==".."||strings.HasPrefix(r.Path,"../")||!video[strings.ToLower(filepath.Ext(r.Path))]{return nil}
	u,e:=lock("progress",false)
	if e!=nil{return e}
	defer u()
	m:=map[string]Progress{}
	if e=read("progress.json",&m);e!=nil&&!os.IsNotExist(e){return e}
	if m==nil{m=map[string]Progress{}}
	old:=m[r.Path]
	p,e:=mergePlaybackCheckpoint(old,r.Progress,r.On)
	if e!=nil||p==old{return nil}
	m[r.Path]=p
	return writePlaybackHistory(m)
}
