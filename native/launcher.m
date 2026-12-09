#if __has_include(<Cocoa/Cocoa.h>)
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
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
static NSTask *task;
@interface FHDelegate:NSObject
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(id)sender;
- (void)applicationWillTerminate:(id)note;
@end
@implementation FHDelegate
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(id)sender {return 1;}
- (void)applicationWillTerminate:(id)note {if ([task isRunning]) [task terminate];}
@end
int main(void){ @autoreleasepool {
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
 NSRect r={{0,0},{1050,720}}; NSWindow *win=[[NSWindow alloc] initWithContentRect:r styleMask:15 backing:2 defer:0]; [win setTitle:@"Hub — Семейный кинотеатр"]; [win setMinSize:(NSSize){720,520}]; [win setReleasedWhenClosed:0]; WKWebView *view=[[WKWebView alloc] initWithFrame:r configuration:[WKWebViewConfiguration new]]; [view setAutoresizingMask:18]; [win setContentView:view]; [view loadRequest:[NSURLRequest requestWithURL:[NSURL URLWithString:url]]]; [win center]; [win makeKeyAndOrderFront:nil]; [app activateIgnoringOtherApps:1]; [app run];
 } return 0; }
