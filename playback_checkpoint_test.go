package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckpointSurvivesRestartAndNativeRecovery(t *testing.T){
	t.Setenv("FH_TEST_HOME",t.TempDir());initPaths()
	rel:="Сериал/Сезон 1/Серия 02.mp4"
	f:=filepath.Join(library,rel)
	if e:=os.MkdirAll(filepath.Dir(f),0700);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(f,[]byte("test media bytes"),0600);e!=nil{t.Fatal(e)}
	at:=time.Now().UnixMilli()-10000
	u,close,e:=serve();if e!=nil{t.Fatal(e)}
	post:=func(url string,p Progress)Progress{
		b,_:=json.Marshal(map[string]any{"action":"progress-checkpoint","path":rel,"progress":p})
		req,e:=http.NewRequest("POST",url+"api/action",bytes.NewReader(b));if e!=nil{t.Fatal(e)}
		req.Header.Set("X-Family-Hub","1")
		resp,e:=http.DefaultClient.Do(req);if e!=nil{t.Fatal(e)}
		defer resp.Body.Close()
		var result struct{OK bool;Progress Progress;Message string}
		if e=json.NewDecoder(resp.Body).Decode(&result);e!=nil||!result.OK{t.Fatal(result,e)}
		return result.Progress
	}
	p:=post(u,Progress{Position:1200,Duration:2700,CheckpointAt:at})
	if p.Position!=1200||!p.Resume||p.Done{t.Fatal(p)}
	// Simulate abrupt shutdown before the final HTTP request is sent.
	if e=write(nativeCheckpointFile,playbackRecovery{Path:rel,Progress:Progress{Position:1234,Duration:2700,CheckpointAt:at+1000}});e!=nil{t.Fatal(e)}
	close()
	initPaths()
	u,close,e=serve();if e!=nil{t.Fatal(e)};defer close()
	req,e:=http.NewRequest("GET",u+"api/progress",nil);if e!=nil{t.Fatal(e)}
	q:=req.URL.Query();q.Set("path",rel);req.URL.RawQuery=q.Encode()
	resp,e:=http.DefaultClient.Do(req);if e!=nil{t.Fatal(e)}
	var result struct{OK bool;Progress Progress}
	if e=json.NewDecoder(resp.Body).Decode(&result);e!=nil||!result.OK||result.Progress.Position!=1234||!result.Progress.Resume{t.Fatal(result,e)}
	resp.Body.Close()
	if p=post(u,Progress{Position:10,Duration:2700,CheckpointAt:at+500});p.Position!=1234{t.Fatal("late checkpoint overwrote newer one",p)}
	if list:=movies();len(list)!=1||list[0].Progress.Position!=1234{t.Fatal(list)}
	// Ensure the byte-range transport supports a media seek.
	r,e:=http.NewRequest("GET",u+"media?"+q.Encode(),nil);if e!=nil{t.Fatal(e)}
	r.Header.Set("Range","bytes=5-9")
	rangeResponse,e:=http.DefaultClient.Do(r);if e!=nil{t.Fatal(e)}
	defer rangeResponse.Body.Close()
	if rangeResponse.StatusCode!=http.StatusPartialContent{t.Fatal(rangeResponse.StatusCode)}
}
func TestCheckpointReplayAndManualMark(t *testing.T){
	t.Setenv("FH_TEST_HOME",t.TempDir());initPaths()
	at:=time.Now().UnixMilli()-1000
	old:=Progress{Position:3600,Duration:3600,Done:true,CheckpointAt:at}
	p,e:=mergePlaybackCheckpoint(old,Progress{Position:1200,Duration:3600,CheckpointAt:at+1},false)
	if e!=nil||!p.Done||!p.Resume||p.Position!=1200{t.Fatal(p,e)}
	p2,e:=mergePlaybackCheckpoint(p,Progress{Position:0,CheckpointAt:at+2},false)
	if e!=nil||p2!=p{t.Fatal("transient zero erased history",p2,e)}
	p2,e=mergePlaybackCheckpoint(p,Progress{Position:0,Duration:3600,CheckpointAt:at+3},true)
	if e!=nil||p2.Position!=0||p2.Resume||!p2.Done{t.Fatal("explicit seek",p2,e)}
	p2,e=mergePlaybackCheckpoint(p,Progress{Position:3600,Duration:3600,Done:true,CheckpointAt:at+4},false)
	if e!=nil||p2.Resume||!p2.Done{t.Fatal("completed replay",p2,e)}
	rel:="film.mp4"
	if _,e=storeProgress(rel,p,"progress-checkpoint",false);e!=nil{t.Fatal(e)}
	if e=write(nativeCheckpointFile,playbackRecovery{Path:rel,Progress:p});e!=nil{t.Fatal(e)}
	if _,e=storeProgress(rel,Progress{},"progress-mark",false);e!=nil{t.Fatal(e)}
	if e=recoverPlaybackCheckpoint();e!=nil{t.Fatal(e)}
	if got:=progressMap()[rel];got.Position!=0||got.Resume||got.Done{t.Fatal("old journal undid manual reset",got)}
}
