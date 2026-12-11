#ifndef HUB_FN_AGENT_H
#define HUB_FN_AGENT_H
#import <CoreGraphics/CoreGraphics.h>
#include "fn_hotkey.h"
#include "fn_remap.h"

static CFMachPortRef hubFnTap=NULL;
static CFRunLoopSourceRef hubFnSource=NULL;
static HubFnGesture hubFnGesture={0};
static NSString *hubFnBase;
static NSString *hubFnState=@"starting";
static BOOL hubFnAsked=NO;
static BOOL hubFKeysReady=NO;
static uint64_t hubFKeysChecked=0;

static uint64_t hubFnNow(void) {
    return (uint64_t)(NSProcessInfo.processInfo.systemUptime*1000.0);
}
static void hubFnStatus(NSString *state) {
    hubFnState=state;
    NSDictionary *status=@{@"state":state,@"at":@((long long)NSDate.date.timeIntervalSince1970)};
    NSData *data=[NSJSONSerialization dataWithJSONObject:status options:0 error:NULL];
    [data writeToFile:[hubFnBase stringByAppendingPathComponent:@"fn-status.json"] options:NSDataWritingAtomic error:NULL];
}
static NSRunningApplication *hubFnTarget(void) {
    NSRunningApplication *app=NSWorkspace.sharedWorkspace.frontmostApplication;
    if(!app||app.terminated||app.activationPolicy!=NSApplicationActivationPolicyRegular||
       app.processIdentifier==NSProcessInfo.processInfo.processIdentifier)return nil;
    NSString *bid=app.bundleIdentifier ?: @"";
    if([@[@"com.apple.finder",@"com.apple.dock",@"com.apple.loginwindow",@"com.apple.systemuiserver"] containsObject:bid])return nil;
    return app;
}
static void hubOpenShortcut(CGKeyCode key){
    if([NSFileManager.defaultManager fileExistsAtPath:[hubFnBase stringByAppendingPathComponent:@"fn-disabled"]])return;
    if(key==79){ // F18 -> Cinema
        NSString *request=[hubFnBase stringByAppendingPathComponent:@"open-cinema"];
        NSString *stamp=[NSString stringWithFormat:@"%lld",(long long)NSDate.date.timeIntervalSince1970];
        if(![stamp writeToFile:request atomically:YES encoding:NSUTF8StringEncoding error:NULL])return;
        [NSWorkspace.sharedWorkspace openURL:[NSURL fileURLWithPath:@"/Applications/Family Hub.app"]];
    }else if(key==80){ // F19 -> Telegram
        NSURL *url=[NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:@"ru.keepcoder.Telegram"];
        if(!url)url=[NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:@"org.telegram.desktop"];
        if(url)[NSWorkspace.sharedWorkspace openURL:url];
        else [NSWorkspace.sharedWorkspace openURL:[NSURL URLWithString:@"https://web.telegram.org/"]];
    }else if(key==90){ // F20 -> YouTube
        @try {
            NSTask *task=[NSTask new];task.launchPath=@"/usr/bin/open";task.arguments=@[@"-a",@"Safari",@"https://www.youtube.com/"];[task launch];
        }@catch(NSException *e){}
    }
}
static CGEventRef hubFnEvent(CGEventTapProxy proxy,CGEventType type,CGEventRef event,void *context) {
    @autoreleasepool {
        if(type==kCGEventTapDisabledByTimeout||type==kCGEventTapDisabledByUserInput){
            hubFnReset(&hubFnGesture);
            if(hubFnTap)CGEventTapEnable(hubFnTap,true);
            return event;
        }
        // Listen only: ordinary modifiers, Caps Lock and Fn combinations are untouched.
        if(type!=kCGEventFlagsChanged){
            hubFnOtherInput(&hubFnGesture);
            if(type==kCGEventKeyDown&&hubFKeysReady){
                CGKeyCode code=(CGKeyCode)CGEventGetIntegerValueField(event,kCGKeyboardEventKeycode);
                CGEventFlags mods=CGEventGetFlags(event)&(kCGEventFlagMaskCommand|kCGEventFlagMaskControl|kCGEventFlagMaskAlternate|kCGEventFlagMaskShift|kCGEventFlagMaskSecondaryFn);
                if((code==79||code==80||code==90)&&!mods&&!hubFnGesture.down&&!CGEventGetIntegerValueField(event,kCGKeyboardEventAutorepeat))
                    dispatch_async(dispatch_get_main_queue(),^{hubOpenShortcut(code);});
            }
            return event;
        }
        CGKeyCode key=(CGKeyCode)CGEventGetIntegerValueField(event,kCGKeyboardEventKeycode);
        if(key!=63){hubFnOtherInput(&hubFnGesture);return event;}
        CGEventFlags flags=CGEventGetFlags(event);
        bool mods=(flags&(kCGEventFlagMaskCommand|kCGEventFlagMaskControl|kCGEventFlagMaskAlternate|kCGEventFlagMaskShift))!=0;
        NSRunningApplication *target=hubFnTarget();
        int pid=target?target.processIdentifier:0;
        if(flags&kCGEventFlagMaskSecondaryFn)hubFnDown(&hubFnGesture,hubFnNow(),pid,mods);
        else if(hubFnUp(&hubFnGesture,hubFnNow(),pid,mods)){
            // Normal termination is equivalent to Quit, never forceTerminate.
            // Revalidate the frontmost app on the main queue.
            dispatch_async(dispatch_get_main_queue(),^{
                NSRunningApplication *front=hubFnTarget();
                if(front&&front.processIdentifier==pid&&![NSFileManager.defaultManager fileExistsAtPath:[hubFnBase stringByAppendingPathComponent:@"fn-disabled"]])[front terminate];
            });
        }
        return event;
    }
}
static void hubFnDetach(void) {
    hubFnReset(&hubFnGesture);
    if(hubFnSource){CFRunLoopRemoveSource(CFRunLoopGetMain(),hubFnSource,kCFRunLoopCommonModes);CFRelease(hubFnSource);hubFnSource=NULL;}
    if(hubFnTap){CFMachPortInvalidate(hubFnTap);CFRelease(hubFnTap);hubFnTap=NULL;}
}
static void hubFnPoll(void) {
    if([NSFileManager.defaultManager fileExistsAtPath:[hubFnBase stringByAppendingPathComponent:@"fn-disabled"]]){hubFnDetach();if(hubFKeysReady)hubHIDSet(NO);hubFKeysReady=NO;hubFnStatus(@"disabled");return;}
    NSString *request=[hubFnBase stringByAppendingPathComponent:@"fn-request-permission"];
    BOOL askedByUser=[NSFileManager.defaultManager fileExistsAtPath:request];
    if(askedByUser)[NSFileManager.defaultManager removeItemAtPath:request error:NULL];
    BOOL allowed=CGPreflightListenEventAccess();
    if(!allowed){
        hubFnDetach();
        if(hubFKeysReady||hubFKeysChecked==0)hubHIDSet(NO);
        hubFKeysReady=NO;hubFKeysChecked=hubFnNow();
        hubFnStatus(@"permission");
        if(askedByUser&&!hubFnAsked){hubFnAsked=YES;CGRequestListenEventAccess();}
        return;
    }
    hubFnAsked=NO;
    if(!hubFnTap){
        CGEventMask mask=CGEventMaskBit(kCGEventFlagsChanged)|CGEventMaskBit(kCGEventKeyDown)|
            CGEventMaskBit(kCGEventLeftMouseDown)|CGEventMaskBit(kCGEventRightMouseDown)|CGEventMaskBit(kCGEventOtherMouseDown);
        hubFnTap=CGEventTapCreate(kCGSessionEventTap,kCGHeadInsertEventTap,kCGEventTapOptionListenOnly,mask,hubFnEvent,NULL);
        if(hubFnTap){
            hubFnSource=CFMachPortCreateRunLoopSource(kCFAllocatorDefault,hubFnTap,0);
            if(hubFnSource){CFRunLoopAddSource(CFRunLoopGetMain(),hubFnSource,kCFRunLoopCommonModes);CGEventTapEnable(hubFnTap,true);}
            else hubFnDetach();
        }
    }
    if(hubFnTap&&!CGEventTapIsEnabled(hubFnTap)){hubFnReset(&hubFnGesture);CGEventTapEnable(hubFnTap,true);}
    BOOL listening=hubFnTap&&CGEventTapIsEnabled(hubFnTap);
    if(listening&&(hubFKeysChecked==0||hubFnNow()-hubFKeysChecked>=20000)){
        hubFKeysReady=hubHIDSet(YES);if(!hubFKeysReady)hubHIDSet(NO);hubFKeysChecked=hubFnNow();
    }else if(!listening&&hubFKeysReady){hubHIDSet(NO);hubFKeysReady=NO;}
    hubFnStatus(listening?(hubFKeysReady?@"ready-v2":@"fn-only"):@"unavailable");
}
static int hubFnAgent(void) {
    // Separate, persistent user-level helper; no Dock icon, no key logs.
    NSApplication *app=NSApplication.sharedApplication;
    [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
    hubFnBase=[NSHomeDirectory() stringByAppendingPathComponent:@"Library/Application Support/Family Hub"];
    NSString *lockPath=[hubFnBase stringByAppendingPathComponent:@"fn-agent.lock"];
    int fd=open(lockPath.fileSystemRepresentation,O_CREAT|O_RDWR|O_NOFOLLOW,0600);
    if(fd<0)return 1;
    fcntl(fd,F_SETFD,FD_CLOEXEC);
    if(flock(fd,LOCK_EX|LOCK_NB)!=0){close(fd);return 0;}
    hubFnPoll();
    [NSTimer scheduledTimerWithTimeInterval:5.0 repeats:YES block:^(NSTimer *timer){hubFnPoll();}];
    [app run];
    hubFnDetach();hubHIDSet(NO);close(fd);
    return 0;
}
#endif
