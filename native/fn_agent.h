#ifndef HUB_FN_AGENT_H
#define HUB_FN_AGENT_H
#import <CoreGraphics/CoreGraphics.h>
#import <Carbon/Carbon.h>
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
static BOOL hubHIDBusy=NO;
static BOOL hubHIDWant=NO;
static BOOL hubListening=NO;
static dispatch_queue_t hubHIDQueue;
static NSString *hubHIDDetail=@"";
static EventHotKeyRef hubCarbonKeys[3]={NULL,NULL,NULL};
static EventHandlerRef hubCarbonHandler=NULL;
static BOOL hubCarbonReady=NO;

static uint64_t hubFnNow(void) {
    return (uint64_t)(NSProcessInfo.processInfo.systemUptime*1000.0);
}
static void hubFnStatus(NSString *state) {
    hubFnState=state;
    NSDictionary *status=@{@"state":state,@"at":@((long long)NSDate.date.timeIntervalSince1970),@"version":@3,@"fn":@(hubListening),@"keys":@(hubFKeysReady),@"detail":hubHIDDetail ?: @""};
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
    if(key==79||key==99){ // F18 or F3 -> Cinema
        NSString *request=[hubFnBase stringByAppendingPathComponent:@"open-cinema"];
        NSString *stamp=[NSString stringWithFormat:@"%lld",(long long)NSDate.date.timeIntervalSince1970];
        if(![stamp writeToFile:request atomically:YES encoding:NSUTF8StringEncoding error:NULL])return;
        [NSWorkspace.sharedWorkspace openURL:[NSURL fileURLWithPath:@"/Applications/Family Hub.app"]];
    }else if(key==80||key==118){ // F19 or F4 -> Telegram
        NSURL *url=[NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:@"ru.keepcoder.Telegram"];
        if(!url)url=[NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:@"org.telegram.desktop"];
        if(url)[NSWorkspace.sharedWorkspace openURL:url];
        else [NSWorkspace.sharedWorkspace openURL:[NSURL URLWithString:@"https://web.telegram.org/"]];
    }else if(key==90||key==98){ // F20 or F7 -> YouTube
        @try {
            NSTask *task=[NSTask new];task.launchPath=@"/usr/bin/open";task.arguments=@[@"-a",@"Safari",@"https://www.youtube.com/"];[task launch];
        }@catch(NSException *e){}
    }
}
// Carbon hotkeys for reserved F18/F19/F20 are independent of the Fn
// input-monitoring grant and consume the registered hotkey at the system level.
static OSStatus hubCarbonEvent(EventHandlerCallRef next,EventRef event,void *context){
    EventHotKeyID id={0};
    if(GetEventParameter(event,kEventParamDirectObject,typeEventHotKeyID,NULL,sizeof(id),NULL,&id)!=noErr||id.signature!=0x4855424b)return eventNotHandledErr;
    if(id.id<1||id.id>3)return eventNotHandledErr;
    if(hubFKeysReady){CGKeyCode codes[]={79,80,90};hubOpenShortcut(codes[id.id-1]);}
    return noErr;
}
static void hubCarbonStop(void){
    for(int i=0;i<3;i++){if(hubCarbonKeys[i]){UnregisterEventHotKey(hubCarbonKeys[i]);hubCarbonKeys[i]=NULL;}}
    if(hubCarbonHandler){RemoveEventHandler(hubCarbonHandler);hubCarbonHandler=NULL;}
    hubCarbonReady=NO;
}
static BOOL hubCarbonStart(void){
    if(hubCarbonReady)return YES;
    EventTypeSpec kind={kEventClassKeyboard,kEventHotKeyPressed};
    if(InstallEventHandler(GetApplicationEventTarget(),hubCarbonEvent,1,&kind,NULL,&hubCarbonHandler)!=noErr)return NO;
    UInt32 codes[]={kVK_F18,kVK_F19,kVK_F20};
    for(UInt32 i=0;i<3;i++){
        EventHotKeyID id={0x4855424b,i+1};
        if(RegisterEventHotKey(codes[i],0,id,GetApplicationEventTarget(),0,&hubCarbonKeys[i])!=noErr){hubCarbonStop();return NO;}
    }
    hubCarbonReady=YES;return YES;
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
            if(type==kCGEventKeyDown){
                CGKeyCode code=(CGKeyCode)CGEventGetIntegerValueField(event,kCGKeyboardEventKeycode);
                CGEventFlags mods=CGEventGetFlags(event)&(kCGEventFlagMaskCommand|kCGEventFlagMaskControl|kCGEventFlagMaskAlternate|kCGEventFlagMaskShift|kCGEventFlagMaskSecondaryFn);
                if(((!hubCarbonReady&&hubFKeysReady&&(code==79||code==80||code==90))||code==99||code==118||code==98)&&!mods&&!hubFnGesture.down&&!CGEventGetIntegerValueField(event,kCGKeyboardEventAutorepeat))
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
// The HID subprocess never runs on the event-tap run loop. Fn remains
// responsive even if hidutil hangs, errors, or finds no matching keyboard.
static void hubHIDSchedule(BOOL enable){
    hubHIDWant=enable;
    if(hubHIDBusy)return;
    hubHIDBusy=YES;
    dispatch_async(hubHIDQueue,^{
        BOOL ok=hubHIDSet(enable);
        NSString *detail=[hubHIDLastError copy];
        if(enable&&!ok)hubHIDSet(NO);
        dispatch_async(dispatch_get_main_queue(),^{
            hubHIDBusy=NO;hubFKeysChecked=hubFnNow();
            hubFKeysReady=enable&&ok&&hubHIDWant&&(hubListening||hubCarbonReady);
            hubHIDDetail=ok?@"":(detail ?: @"Не удалось проверить переназначение");
            if(hubHIDWant!=enable)hubHIDSchedule(hubHIDWant);
            hubFnStatus(hubListening?(hubFKeysReady?@"ready-v3":@"fn-only"):(hubFKeysReady?@"keys-only":@"permission"));
        });
    });
}
static void hubFnPoll(void) {
    BOOL disabled=[NSFileManager.defaultManager fileExistsAtPath:[hubFnBase stringByAppendingPathComponent:@"fn-disabled"]];
    NSString *request=[hubFnBase stringByAppendingPathComponent:@"fn-request-permission"];
    BOOL askedByUser=[NSFileManager.defaultManager fileExistsAtPath:request];
    if(askedByUser)[NSFileManager.defaultManager removeItemAtPath:request error:NULL];
    if(disabled){
        hubFnDetach();hubCarbonStop();hubListening=NO;hubFKeysReady=NO;
        if(hubHIDWant||hubFKeysChecked==0)hubHIDSchedule(NO);
        hubFnStatus(@"disabled");return;
    }
    hubCarbonStart();
    BOOL allowed=CGPreflightListenEventAccess();
    // Try the same listen-only session tap as the working 1.2.20 helper.
    // The creation result is authoritative; a stale preflight result must not
    // prevent an otherwise permitted tap from being created.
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
    hubListening=hubFnTap&&CGEventTapIsEnabled(hubFnTap);
    if(!hubListening&&!hubCarbonReady){
        hubFKeysReady=NO;
        if(hubHIDWant||hubFKeysChecked==0)hubHIDSchedule(NO);
    }else if(!hubHIDBusy&&(!hubHIDWant||hubFKeysChecked==0||hubFnNow()-hubFKeysChecked>=20000))hubHIDSchedule(YES);
    if(hubListening)hubFnAsked=NO;
    hubFnStatus(hubListening?(hubFKeysReady?@"ready-v3":@"fn-only"):(hubFKeysReady?@"keys-only":allowed?@"unavailable":@"permission"));
    if(!hubListening&&askedByUser&&!allowed&&!hubFnAsked){hubFnAsked=YES;CGRequestListenEventAccess();}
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
    hubHIDQueue=dispatch_queue_create("local.familyhub.hid",DISPATCH_QUEUE_SERIAL);
    hubFnPoll();
    [NSTimer scheduledTimerWithTimeInterval:5.0 repeats:YES block:^(NSTimer *timer){hubFnPoll();}];
    [app run];
    hubFnDetach();hubCarbonStop();close(fd);
    return 0;
}
#endif
