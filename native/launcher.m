#if __has_include(<Cocoa/Cocoa.h>)
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <AVFoundation/AVFoundation.h>
#include <stdio.h>
#include <math.h>
#include <string.h>
#include <sys/file.h>
#include <fcntl.h>
#include <unistd.h>
#include <errno.h>
#include <stdlib.h>
#include "fn_agent.h"
#include "direct_keys.h"
#else
typedef signed char BOOL; typedef unsigned long NSUInteger; typedef long NSInteger; typedef double CGFloat; typedef struct {double x,y;} NSPoint; typedef struct {double width,height;} NSSize; typedef struct {NSPoint origin; NSSize size;} NSRect;
#define nil ((id)0)
@interface NSObject + (id)alloc; + (id)new; - (id)init; @end
@interface NSString:NSObject + (id)stringWithContentsOfFile:(id)p encoding:(NSUInteger)e error:(void*)err; - (id)stringByAppendingPathComponent:(id)p; - (NSUInteger)length; @end
@interface NSArray:NSObject + (id)arrayWithObjects:(const id[])objects count:(NSUInteger)count; @end
@interface NSBundle:NSObject + (id)mainBundle; - (id)bundlePath; @end
@interface NSUUID:NSObject + (id)UUID; - (id)UUIDString; @end
@interface NSThread:NSObject + (void)sleepForTimeInterval:(double)t; @end
@interface NSTask:NSObject - (void)setLaunchPath:(id)p; - (void)setArguments:(id)a; - (void)launch; - (BOOL)isRunning; - (void)terminate; @end
@interface NSURL:NSObject + (id)URLWithString:(id)s; @end
@interface NSURLRequest:NSObject + (id)requestWithURL:(id)u; @end
@interface NSFileManager:NSObject + (id)defaultManager; - (BOOL)removeItemAtPath:(id)p error:(void*)e; @end
@interface NSApplication:NSObject + (id)sharedApplication; - (BOOL)setActivationPolicy:(NSInteger)p; - (void)setDelegate:(id)d; - (void)setMainMenu:(id)m; - (void)activateIgnoringOtherApps:(BOOL)b; - (void)run; - (void)terminate:(id)s; @end
@interface NSWindow:NSObject - (id)initWithContentRect:(NSRect)r styleMask:(NSUInteger)s backing:(NSUInteger)b defer:(BOOL)d; - (void)setTitle:(id)t; - (void)setMinSize:(NSSize)s; - (void)setContentView:(id)v; - (void)center; - (void)makeKeyAndOrderFront:(id)s; - (void)setReleasedWhenClosed:(BOOL)b; @end
@interface NSMenu:NSObject - (id)initWithTitle:(id)t; - (void)addItem:(id)i; @end
@interface NSMenuItem:NSObject - (id)initWithTitle:(id)t action:(SEL)a keyEquivalent:(id)k; - (void)setSubmenu:(id)m; @end
@interface NSAlert:NSObject - (void)setMessageText:(id)t; - (void)setInformativeText:(id)t; - (NSInteger)runModal; @end
@interface WKWebViewConfiguration:NSObject @end
@interface WKWebView:NSObject - (id)initWithFrame:(NSRect)r configuration:(id)c; - (void)setAutoresizingMask:(NSUInteger)m; - (id)loadRequest:(id)r; @end
extern NSString *NSTemporaryDirectory(void);
#endif
#if __has_include(<Cocoa/Cocoa.h>)
static BOOL hubEligibleApp(NSRunningApplication *a) {
    if (a.terminated || a.activationPolicy != NSApplicationActivationPolicyRegular) return NO;
    NSString *path = a.bundleURL.path ?: @"";
    if ([a.bundleIdentifier isEqualToString:@"com.apple.finder"] ||
        [path isEqualToString:@"/Applications/Family Hub.app"] ||
        [path.lastPathComponent isEqualToString:@"Family Hub.app"] ||
        [path.lastPathComponent isEqualToString:@"Hub.app"]) return NO;
    return a.processIdentifier > 1 && path.length > 0;
}
static NSString *hubAppIcon(NSRunningApplication *a) {
    NSImage *source = a.icon;
    if (!source) return @"";
    NSImage *image = [[NSImage alloc] initWithSize:NSMakeSize(40,40)];
    [image lockFocus];
    [source drawInRect:NSMakeRect(0,0,40,40) fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1.0];
    NSBitmapImageRep *rep = [[NSBitmapImageRep alloc] initWithFocusedViewRect:NSMakeRect(0,0,40,40)];
    [image unlockFocus];
    NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
    return png ? [png base64EncodedStringWithOptions:0] : @"";
}
static BOOL hubMatches(NSRunningApplication *a, NSString *kind) {
    NSString *bid = a.bundleIdentifier ?: @"";
    NSString *name = a.localizedName ?: @"";
    if ([kind isEqualToString:@"safari"]) return [bid isEqualToString:@"com.apple.Safari"];
    if ([kind isEqualToString:@"telegram"]) return [bid isEqualToString:@"ru.keepcoder.Telegram"] ||
        [bid isEqualToString:@"org.telegram.desktop"] ||
        [name isEqualToString:@"Telegram"] || [name isEqualToString:@"Telegram Desktop"];
    return [kind isEqualToString:@"all"];
}
static int hubThumbnail(NSString *path) {
    AVURLAsset *asset=[AVURLAsset URLAssetWithURL:[NSURL fileURLWithPath:path] options:@{AVURLAssetPreferPreciseDurationAndTimingKey:@NO}];
    AVAssetImageGenerator *generator=[[AVAssetImageGenerator alloc] initWithAsset:asset];
    generator.appliesPreferredTrackTransform=YES;
    generator.maximumSize=CGSizeMake(320,180);
    double seconds=CMTimeGetSeconds(asset.duration);
    double target=isfinite(seconds)&&seconds>0 ? MIN(30.0,seconds*0.15) : 0;
    CGImageRef frame=[generator copyCGImageAtTime:CMTimeMakeWithSeconds(target,600) actualTime:NULL error:NULL];
    if(!frame && target>0) frame=[generator copyCGImageAtTime:kCMTimeZero actualTime:NULL error:NULL];
    if(!frame) return 1;
    NSBitmapImageRep *image=[[NSBitmapImageRep alloc] initWithCGImage:frame];
    CGImageRelease(frame);
    NSData *jpeg=[image representationUsingType:NSBitmapImageFileTypeJPEG properties:@{NSImageCompressionFactor:@0.78}];
    if(!jpeg || jpeg.length>1048576) return 1;
    return fwrite(jpeg.bytes,1,jpeg.length,stdout)==jpeg.length ? 0 : 1;
}
// Only mounted, local physical USB volumes are offered to the UI.
static NSArray *hubUSBVolumes(void) {
    NSMutableArray *out=[NSMutableArray array];
    NSArray *keys=@[NSURLVolumeIsLocalKey,NSURLVolumeIsInternalKey,NSURLVolumeIsReadOnlyKey,NSURLVolumeNameKey];
    for(NSURL *url in [NSFileManager.defaultManager mountedVolumeURLsIncludingResourceValuesForKeys:keys options:NSVolumeEnumerationSkipHiddenVolumes]){
        NSString *path=url.path;
        if(![path hasPrefix:@"/Volumes/"] || path.pathComponents.count!=3) continue;
        NSDictionary *res=[url resourceValuesForKeys:keys error:NULL];
        if(![res[NSURLVolumeIsLocalKey] boolValue] || [res[NSURLVolumeIsInternalKey] boolValue]) continue;
        @try {
            NSTask *disk=[NSTask new];
            disk.launchPath=@"/usr/sbin/diskutil";disk.arguments=@[@"info",@"-plist",path];
            NSPipe *pipe=[NSPipe pipe];disk.standardOutput=pipe;disk.standardError=[NSFileHandle fileHandleWithNullDevice];
            [disk launch];NSData *data=[[pipe fileHandleForReading] readDataToEndOfFile];[disk waitUntilExit];
            if(disk.terminationStatus!=0) continue;
            NSDictionary *info=[NSPropertyListSerialization propertyListWithData:data options:NSPropertyListImmutable format:NULL error:NULL];
            if(![info isKindOfClass:NSDictionary.class] || ![info[@"BusProtocol"] isKindOfClass:NSString.class] || [info[@"BusProtocol"] caseInsensitiveCompare:@"USB"]!=NSOrderedSame || [info[@"Internal"] boolValue]) continue;
            NSString *dev=info[@"DeviceIdentifier"],*mount=info[@"MountPoint"];
            if(![dev isKindOfClass:NSString.class] || ![mount isEqualToString:path]) continue;
            NSString *uuid=info[@"VolumeUUID"] ?: info[@"DiskUUID"] ?: @"";
            NSString *format=info[@"FilesystemType"] ?: @"";
            [out addObject:@{@"id":dev,@"path":path,@"name":res[NSURLVolumeNameKey] ?: path.lastPathComponent,@"uuid":uuid,@"format":format,@"readonly":@([res[NSURLVolumeIsReadOnlyKey] boolValue] || [info[@"ReadOnlyVolume"] boolValue] || (info[@"WritableVolume"]!=nil && ![info[@"WritableVolume"] boolValue]))}];
        } @catch(NSException *exception) { continue; }
    }
    return out;
}
static int hubControl(int argc, const char *argv[]) {
    @autoreleasepool {
        if (argc < 3) return 2;
        NSString *action = [NSString stringWithUTF8String:argv[2]];
        if ([action isEqualToString:@"direct-keys"]) return hubDirectKeys(YES);
        if ([action isEqualToString:@"direct-restore"]) return hubDirectKeys(NO);
        if ([action isEqualToString:@"volumes"]) {
            NSData *json=[NSJSONSerialization dataWithJSONObject:hubUSBVolumes() options:0 error:NULL];
            if(!json) return 1;
            return fwrite(json.bytes,1,json.length,stdout)==json.length ? 0 : 1;
        }
        if ([action isEqualToString:@"publish"] && argc==5) {
            // Atomic, exclusive rename on the same volume; never overwrite a file.
            if(renamex_np(argv[3],argv[4],RENAME_EXCL)==0) return 0;
            if(errno!=ENOTSUP && errno!=EINVAL) return 1;
            // Some FAT-family drivers do not implement RENAME_EXCL.
            // NSFileManager also refuses to overwrite an existing destination.
            NSString *src=[NSString stringWithUTF8String:argv[3]],*dst=[NSString stringWithUTF8String:argv[4]];
            return [NSFileManager.defaultManager moveItemAtPath:src toPath:dst error:NULL] ? 0 : 1;
        }
        if ([action isEqualToString:@"thumbnail"] && argc == 4) return hubThumbnail([NSString stringWithUTF8String:argv[3]]);
        if ([action isEqualToString:@"list"]) {
            NSMutableArray *list = [NSMutableArray array];
            for (NSRunningApplication *a in NSWorkspace.sharedWorkspace.runningApplications) {
                if (!hubEligibleApp(a)) continue;
                [list addObject:@{@"name": a.localizedName ?: @"Программа",
                    @"pid": @(a.processIdentifier), @"id": a.bundleIdentifier ?: @"",
                    @"kind": hubMatches(a,@"safari") ? @"safari" : hubMatches(a,@"telegram") ? @"telegram" : @"other",
                    @"icon": hubAppIcon(a)}];
            }
            NSData *json = [NSJSONSerialization dataWithJSONObject:list options:0 error:NULL];
            if (!json) return 1;
            fwrite(json.bytes,1,json.length,stdout);
            return 0;
        }
        if ([action isEqualToString:@"quit"] && argc == 4) {
            NSString *kind = [NSString stringWithUTF8String:argv[3]];
            if (![@[@"all",@"safari",@"telegram"] containsObject:kind]) return 2;
            BOOL ok = YES;
            for (NSRunningApplication *a in NSWorkspace.sharedWorkspace.runningApplications) {
                if (!hubEligibleApp(a) || !hubMatches(a,kind)) continue;
                // Normal quit, never forceTerminate: unsaved documents can be saved.
                if (![a terminate]) ok = NO;
            }
            return ok ? 0 : 1;
        }
        if ([action isEqualToString:@"trash"] && argc == 4) {
            NSString *path = [NSString stringWithUTF8String:argv[3]];
            NSError *error = nil;
            BOOL ok = [NSFileManager.defaultManager trashItemAtURL:[NSURL fileURLWithPath:path] resultingItemURL:NULL error:&error];
            if (!ok) fprintf(stderr,"%s\n",error.localizedDescription.UTF8String ?: "Trash failed");
            return ok ? 0 : 1;
        }
        return 2;
    }
}
#endif
static NSTask *task;
#if __has_include(<Cocoa/Cocoa.h>)
@interface FHDelegate:NSObject <NSApplicationDelegate,NSWindowDelegate,WKScriptMessageHandler>
@property(nonatomic,weak) NSWindow *window;
@property(nonatomic,weak) WKWebView *webView;
@property(nonatomic) BOOL fullscreenTransition;
@property(nonatomic) BOOL playerFullscreen;
@property(nonatomic) BOOL playerActive;
@property(nonatomic) BOOL usbActive;
@property(nonatomic) BOOL closePending;
@property(nonatomic) long long lastCheckpointAt;
#else
@interface FHDelegate:NSObject
#endif
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(id)sender;
- (void)applicationWillTerminate:(id)note;
@end
@implementation FHDelegate
#if __has_include(<Cocoa/Cocoa.h>)
// The last valid position is persisted outside WebKit and the HTTP engine.
- (void)persistPlaybackCheckpoint:(NSDictionary *)record {
    NSString *path=record[@"path"]; NSDictionary *progress=record[@"progress"];
    if(![path isKindOfClass:NSString.class] || path.length==0 || path.length>4096 ||
       [path hasPrefix:@"/"] || [path.pathComponents containsObject:@".."] ||
       ![progress isKindOfClass:NSDictionary.class] ||
       ![progress[@"checkpointAt"] isKindOfClass:NSNumber.class] ||
       ![progress[@"position"] isKindOfClass:NSNumber.class] ||
       ![progress[@"duration"] isKindOfClass:NSNumber.class]) return;
    double pos=[progress[@"position"] doubleValue],dur=[progress[@"duration"] doubleValue];
    long long at=[progress[@"checkpointAt"] longLongValue];
    if(!isfinite(pos)||!isfinite(dur)||pos<0||dur<0||at<=self.lastCheckpointAt||
       at>(long long)(NSDate.date.timeIntervalSince1970*1000)+300000) return;
    NSData *data=[NSJSONSerialization dataWithJSONObject:record options:0 error:NULL];
    if(!data||data.length>32768) return;
    NSString *dir=[NSHomeDirectory() stringByAppendingPathComponent:@"Library/Application Support/Family Hub"];
    NSString *dest=[dir stringByAppendingPathComponent:@"playback-recovery.json"];
    NSString *pattern=[dir stringByAppendingPathComponent:@".playback-recovery-XXXXXX"];
    char *tmp=strdup(pattern.fileSystemRepresentation);
    if(!tmp)return;
    int fd=mkstemp(tmp);
    if(fd<0){free(tmp);return;}
    const unsigned char *ptr=data.bytes; size_t left=data.length;
    while(left>0){ssize_t n=write(fd,ptr,left);if(n<0&&errno==EINTR)continue;if(n<=0)break;ptr+=n;left-=(size_t)n;}
    BOOL ok=left==0;
    if(ok && fcntl(fd,F_FULLFSYNC)!=0)ok=fsync(fd)==0;
    if(close(fd)!=0)ok=NO;
    if(ok&&rename(tmp,dest.fileSystemRepresentation)==0){
        self.lastCheckpointAt=at;
        int dfd=open(dir.fileSystemRepresentation,O_RDONLY);if(dfd>=0){fsync(dfd);close(dfd);}
        [self.webView evaluateJavaScript:[NSString stringWithFormat:@"window.hubCheckpointSaved && window.hubCheckpointSaved(%lld)",at] completionHandler:nil];
    }else unlink(tmp);
    free(tmp);
}
- (void)finishClose {
    if (!self.closePending) return;
    self.closePending=NO;
    [NSApp replyToApplicationShouldTerminate:YES];
}
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    if (self.usbActive) {
        NSAlert *alert=[NSAlert new];alert.messageText=@"Идёт копирование на флешку";
        alert.informativeText=@"Дождитесь окончания копирования и сообщения о безопасном извлечении.";
        [alert runModal];return NSTerminateCancel;
    }
    if (!self.playerActive || !self.webView || ![task isRunning]) return NSTerminateNow;
    if(self.closePending) return NSTerminateLater;
    self.closePending=YES;
    [self.webView evaluateJavaScript:@"window.hubPrepareToClose && window.hubPrepareToClose(); true" completionHandler:^(id value,NSError *error){
        if(error) [self finishClose];
    }];
    dispatch_after(dispatch_time(DISPATCH_TIME_NOW,8*NSEC_PER_SEC),dispatch_get_main_queue(),^{[self finishClose];});
    return NSTerminateLater;
}
- (BOOL)windowShouldClose:(NSWindow *)sender {
    [NSApp terminate:nil];
    return NO;
}
- (void)notifyPlayerFullscreen {
    NSString *js = self.playerFullscreen ? @"window.hubNativeFullscreenChanged && window.hubNativeFullscreenChanged(true)" : @"window.hubNativeFullscreenChanged && window.hubNativeFullscreenChanged(false)";
    [self.webView evaluateJavaScript:js completionHandler:nil];
}
- (void)userContentController:(WKUserContentController *)controller didReceiveScriptMessage:(WKScriptMessage *)message {
    if (!message.frameInfo.mainFrame ||
        ![message.frameInfo.securityOrigin.host isEqualToString:@"127.0.0.1"]) return;
    if ([message.name isEqualToString:@"hubPlaybackCheckpoint"]) {
        if([message.body isKindOfClass:NSDictionary.class]) [self persistPlaybackCheckpoint:message.body];
        return;
    }
    if(![message.body isKindOfClass:NSNumber.class])return;
    if ([message.name isEqualToString:@"hubCloseSaved"]) {
        if ([message.body boolValue]) [self finishClose];
        else if (self.closePending) {
            self.closePending=NO;
            [NSApp replyToApplicationShouldTerminate:NO];
        }
        return;
    }
    if ([message.name isEqualToString:@"hubUSBReveal"]) {
        if ([message.body boolValue] && !self.playerActive) {
            [NSApp activateIgnoringOtherApps:YES];[self.window makeKeyAndOrderFront:nil];
        }
        return;
    }
    if ([message.name isEqualToString:@"hubUSBActive"]) {
        self.usbActive=[message.body boolValue];return;
    }
    if ([message.name isEqualToString:@"hubPlayerActive"]) {
        self.playerActive=[message.body boolValue];
        return;
    }
    if (![message.name isEqualToString:@"hubPlayerFullscreen"] || self.fullscreenTransition || !self.window) return;
    BOOL desired = [message.body boolValue];
    BOOL windowFullscreen = (self.window.styleMask & NSWindowStyleMaskFullScreen) != 0;
    self.playerFullscreen = desired;
    if (desired != windowFullscreen) {
        self.fullscreenTransition = YES;
        [self.window toggleFullScreen:nil];
    } else {
        [self notifyPlayerFullscreen];
    }
}
- (void)windowDidEnterFullScreen:(NSNotification *)notification {
    self.fullscreenTransition = NO;
    [self notifyPlayerFullscreen];
}
- (void)windowDidExitFullScreen:(NSNotification *)notification {
    self.fullscreenTransition = NO;
    self.playerFullscreen = NO;
    [self notifyPlayerFullscreen];
}
- (void)windowDidFailToEnterFullScreen:(NSWindow *)window {
    self.fullscreenTransition = NO;
    self.playerFullscreen = NO;
    [self notifyPlayerFullscreen];
}
- (void)windowDidFailToExitFullScreen:(NSWindow *)window {
    self.fullscreenTransition = NO;
    self.playerFullscreen = YES;
    [self notifyPlayerFullscreen];
}
#endif
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(id)sender {return 1;}
- (void)applicationWillTerminate:(id)note {if ([task isRunning]) [task terminate];}
@end
int main(int argc, const char *argv[]){ @autoreleasepool {
#if __has_include(<Cocoa/Cocoa.h>)
 if(argc>1 && strcmp(argv[1],"--hub-fn-agent-v1")==0) return hubFnAgent();
 if(argc>1 && strcmp(argv[1],"--hub-direct-keys-v1")==0) return hubDirectKeys(YES);
 if(argc>1 && strcmp(argv[1],"--hub-direct-restore-v1")==0) return hubDirectKeys(NO);
 if(argc>1 && strcmp(argv[1],"--hub-fn-restore-v2")==0) return hubHIDSet(NO)?0:1;
 if(argc>1 && strcmp(argv[1],"--hub-desktop-control-v1")==0) {
     // Helpers never create an ordinary Dock application.
     [[NSApplication sharedApplication] setActivationPolicy:NSApplicationActivationPolicyProhibited];
     return hubControl(argc,argv);
 }
 // Kernel releases the lock on exit/crash. A second launcher cannot start
 // another engine or create another ordinary Dock application.
 NSString *support=[NSHomeDirectory() stringByAppendingPathComponent:@"Library/Application Support/Family Hub"];
 [NSFileManager.defaultManager createDirectoryAtPath:support withIntermediateDirectories:YES attributes:@{NSFilePosixPermissions:@0700} error:NULL];
 NSString *lockPath=[support stringByAppendingPathComponent:@"launcher.lock"];
 int instanceFD=open(lockPath.fileSystemRepresentation,O_CREAT|O_RDWR|O_NOFOLLOW,0600);
 if(instanceFD<0) return 1;
 fcntl(instanceFD,F_SETFD,FD_CLOEXEC);
 if(flock(instanceFD,LOCK_EX|LOCK_NB)!=0){close(instanceFD);return 0;}

#endif
 NSApplication *app=[NSApplication sharedApplication]; [app setActivationPolicy:0]; FHDelegate *delegate=[FHDelegate new]; [app setDelegate:delegate];
 NSMenu *bar=[[NSMenu alloc] initWithTitle:@"Family Hub"]; NSMenuItem *root=[[NSMenuItem alloc] initWithTitle:@"Family Hub" action:0 keyEquivalent:@""]; [bar addItem:root]; NSMenu *menu=[[NSMenu alloc] initWithTitle:@"Family Hub"]; [menu addItem:[[NSMenuItem alloc] initWithTitle:@"Закрыть Family Hub" action:@selector(terminate:) keyEquivalent:@"q"]]; [root setSubmenu:menu];
 // Standard AppKit Edit menu routes keyboard equivalents to the focused WebKit responder.
 NSMenuItem *editRoot=[[NSMenuItem alloc] initWithTitle:@"Правка" action:0 keyEquivalent:@""];
 NSMenu *edit=[[NSMenu alloc] initWithTitle:@"Правка"];
 [edit addItem:[[NSMenuItem alloc] initWithTitle:@"Отменить" action:@selector(undo:) keyEquivalent:@"z"]];
 NSMenuItem *redo=[[NSMenuItem alloc] initWithTitle:@"Повторить" action:@selector(redo:) keyEquivalent:@"Z"];
 [edit addItem:redo];
 [edit addItem:[[NSMenuItem alloc] initWithTitle:@"Вырезать" action:@selector(cut:) keyEquivalent:@"x"]];
 [edit addItem:[[NSMenuItem alloc] initWithTitle:@"Копировать" action:@selector(copy:) keyEquivalent:@"c"]];
 [edit addItem:[[NSMenuItem alloc] initWithTitle:@"Вставить" action:@selector(paste:) keyEquivalent:@"v"]];
 [edit addItem:[[NSMenuItem alloc] initWithTitle:@"Выбрать всё" action:@selector(selectAll:) keyEquivalent:@"a"]];
 [editRoot setSubmenu:edit]; [bar addItem:editRoot]; [app setMainMenu:bar];
 NSString *path=[[[NSBundle mainBundle] bundlePath] stringByAppendingPathComponent:@"Contents/MacOS/familyhub-engine"];
 NSString *portfile=[NSTemporaryDirectory() stringByAppendingPathComponent:[[NSUUID UUID] UUIDString]];
 task=[NSTask new]; [task setLaunchPath:path]; [task setArguments:@[@"gui",portfile]]; [task launch]; NSString *url=nil;
 for(int i=0;i<100;i++){url=[NSString stringWithContentsOfFile:portfile encoding:4 error:0]; if([url length]) break; if(![task isRunning])break; [NSThread sleepForTimeInterval:0.05];}
 [[NSFileManager defaultManager] removeItemAtPath:portfile error:0];
 if(![url length]){ NSAlert *a=[NSAlert new]; [a setMessageText:@"Не удалось запустить Family Hub"]; [a setInformativeText:@"Переустановите приложение из архива."]; [a runModal]; if([task isRunning])[task terminate]; return 1; }
 NSRect r={{0,0},{1050,720}}; NSWindow *win=[[NSWindow alloc] initWithContentRect:r styleMask:15 backing:2 defer:0]; [win setTitle:@"Hub — Семейный кинотеатр"]; [win setMinSize:(NSSize){720,520}]; [win setReleasedWhenClosed:0]; WKWebViewConfiguration *configuration=[WKWebViewConfiguration new];
#if __has_include(<Cocoa/Cocoa.h>)
 [configuration.userContentController addScriptMessageHandler:delegate name:@"hubPlayerFullscreen"];
 [configuration.userContentController addScriptMessageHandler:delegate name:@"hubPlayerActive"];
 [configuration.userContentController addScriptMessageHandler:delegate name:@"hubCloseSaved"];
 [configuration.userContentController addScriptMessageHandler:delegate name:@"hubUSBActive"];
 [configuration.userContentController addScriptMessageHandler:delegate name:@"hubUSBReveal"];
 [configuration.userContentController addScriptMessageHandler:delegate name:@"hubPlaybackCheckpoint"];
 win.collectionBehavior |= NSWindowCollectionBehaviorFullScreenPrimary;
 win.delegate=delegate; delegate.window=win;
#endif
 WKWebView *view=[[WKWebView alloc] initWithFrame:r configuration:configuration];
#if __has_include(<Cocoa/Cocoa.h>)
 delegate.webView=view;
 // React immediately to disk insertion/removal; the web UI also polls.
 for(NSString *event in @[NSWorkspaceDidMountNotification,NSWorkspaceDidUnmountNotification]){
     [NSWorkspace.sharedWorkspace.notificationCenter addObserverForName:event object:nil queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *note){
         [view evaluateJavaScript:@"window.hubScanUSB && window.hubScanUSB()" completionHandler:nil];
     }];
 }
 [NSWorkspace.sharedWorkspace.notificationCenter addObserverForName:NSWorkspaceWillSleepNotification object:nil queue:NSOperationQueue.mainQueue usingBlock:^(NSNotification *note){
     if(delegate.playerActive)[view evaluateJavaScript:@"window.hubCheckpointNow && window.hubCheckpointNow()" completionHandler:nil];
 }];
 // Escape is handled before WebKit's native video controls can consume it.
 [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown handler:^NSEvent *(NSEvent *event){
     if(event.keyCode==49 && delegate.playerActive && !delegate.usbActive && event.window==win &&
        !(event.modifierFlags & (NSEventModifierFlagCommand|NSEventModifierFlagControl|NSEventModifierFlagOption|NSEventModifierFlagShift))){
         if(!event.isARepeat) [view evaluateJavaScript:@"window.hubTogglePlayback && window.hubTogglePlayback()" completionHandler:nil];
         return nil;
     }
     if(delegate.playerActive && !delegate.usbActive && event.window==win && event.keyCode>=123 && event.keyCode<=126 &&
        !(event.modifierFlags & (NSEventModifierFlagCommand|NSEventModifierFlagControl|NSEventModifierFlagOption|NSEventModifierFlagShift))){
         NSString *key=event.keyCode==123?@"ArrowLeft":event.keyCode==124?@"ArrowRight":event.keyCode==125?@"ArrowDown":@"ArrowUp";
         NSString *js=[NSString stringWithFormat:@"window.hubPlayerArrow && window.hubPlayerArrow('%@')",key];
         [view evaluateJavaScript:js completionHandler:nil];
         return nil;
     }
     if(event.keyCode==53 && delegate.playerFullscreen && event.window==win && !delegate.fullscreenTransition){
         delegate.playerFullscreen=NO;
         if(win.styleMask & NSWindowStyleMaskFullScreen){delegate.fullscreenTransition=YES; [win toggleFullScreen:nil];}
         else [delegate notifyPlayerFullscreen];
         return nil;
     }
     return event;
 }];
#endif
 [view setAutoresizingMask:18]; [win setContentView:view]; [view loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:url]]]; [win center]; [win makeKeyAndOrderFront:nil]; [app activateIgnoringOtherApps:1]; [app run];
 } return 0; }
