// Exercise the exact functions embedded in Hub, with a deterministic media element.
const assert=require('node:assert/strict');
const fs=require('node:fs');
const source=fs.readFileSync('index.html','utf8').match(/<script>([\s\S]*?)<\/script>/)[1];
new Function(source);
const a=source.indexOf('function validPosition('),b=source.indexOf('let openingPlayer=false;',a),c=source.indexOf('function playbackSnapshot(done=false)'),d=source.indexOf('async function finishCurrent()',c);
assert(a>=0&&b>a&&c>=0&&d>c);
const run=new Function('assert',`
let screen='player',current={path:'Series/S1/E02.mp4',progress:{position:1200,duration:2700,done:true,resume:true,checkpointAt:100}},resumePending=true,resumeRequested=false,resumeTarget=1200,resumeTimeout,lastPosition=1200,explicitSeek=false,lastCheckpointAt=100,lastCheckpointSignature='',lastCheckpointPromise=Promise.resolve(true),periodicCheckpoint=false,lastCheckpointTick=0,nativeCheckpointAt=0,resumeVerifyUntil=0,leavingPlayer=false,closingPlayer=false,plays=0;
const window={};
const v={readyState:1,duration:2700,_position:0,seeking:false,ended:false,get currentTime(){return this._position},set currentTime(p){this._position=p;this.seeking=true},play(){plays++;return Promise.resolve()}};
const $=id=>id==='vid'?v:{textContent:''};
const clearTimeout=()=>{};
const nativeRecords=[],httpRecords=[];
function nativeMessage(name,record){nativeRecords.push(JSON.parse(JSON.stringify(record)));window.hubCheckpointSaved(record.progress.checkpointAt)}
let networkOK=true;
function writeProgress(action,path,extra){httpRecords.push({action,path,...extra});return Promise.resolve(networkOK)}
`+source.slice(a,b)+source.slice(c,d)+`
return (async()=>{
 assert.equal(resumePosition(current.progress),1200);
 assert.equal(resumePosition({position:1200,duration:2700,done:true}),1200);
 assert.equal(resumePosition({position:2700,duration:2700,done:true}),0);
 attemptResume();assert.equal(v.currentTime,1200);assert(resumePending);assert.equal(plays,0);
 v.seeking=false;attemptResume();assert(!resumePending);assert.equal(plays,1);
 v._position=0.1;rememberPlayerPosition();assert.equal(playbackSnapshot().progress.position,1200);
 v._position=1234;rememberPlayerPosition();assert(await saveVideo());
 assert.equal(nativeRecords[0].progress.position,1234);assert.equal(httpRecords[0].progress.position,1234);
 v.readyState=0;v._position=0;assert.equal(playbackSnapshot().progress.position,1234);
 v.readyState=1;v._position=1250;rememberPlayerPosition();networkOK=false;assert(await saveVideo());
 v._position=1260;lastCheckpointTick=0;periodicCheckpoint=true;periodicSave();
 assert.equal(nativeRecords.at(-1).progress.position,1260);assert.equal(httpRecords.length,2);
 resumeVerifyUntil=0;explicitSeek=true;v._position=0;rememberPlayerPosition();assert.equal(playbackSnapshot().progress.position,0);assert(playbackSnapshot().on);
 console.log('Playback restore, checkpoint, native fallback and seek tests passed');
})()
`);
run(assert).catch(error=>{console.error(error);process.exitCode=1});
