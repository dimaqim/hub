#ifndef HUB_DIRECT_KEYS_H
#define HUB_DIRECT_KEYS_H
#import <Foundation/Foundation.h>
#include <dlfcn.h>

// Map media usages straight to standard F3/F4/F7, not reserved F18/F19/F20.
// The already installed v3 listener accepts the standard keycodes.
static NSArray *hubDirectDesired(void){
 return @[
  @{hubHIDSrc:@(0xff0100000010ULL),hubHIDDst:@(0x70000003cULL)},
  @{hubHIDSrc:@(0xff0100000002ULL),hubHIDDst:@(0x70000003dULL)},
  @{hubHIDSrc:@(0xc000002a2ULL),hubHIDDst:@(0x70000003dULL)},
  @{hubHIDSrc:@(0xc000000b4ULL),hubHIDDst:@(0x700000040ULL)},
  @{hubHIDSrc:@(0xc000000b6ULL),hubHIDDst:@(0x700000040ULL)}
 ];
}
static NSArray *hubDirectMerge(NSArray *current,BOOL enable){
 if(![current isKindOfClass:NSArray.class])return nil;
 NSArray *desired=hubDirectDesired(),*legacy=hubHIDDesired();
 NSMutableArray *out=[NSMutableArray array];
 for(id item in current){
  if(![item isKindOfClass:NSDictionary.class]||[item count]!=2)return nil;
  NSNumber *src=hubHIDNumber(item[hubHIDSrc]),*dst=hubHIDNumber(item[hubHIDDst]);
  if(!src||!dst)return nil;
  NSDictionary *pair=@{hubHIDSrc:src,hubHIDDst:dst};
  // Remove only previous Hub-owned mappings; keep all others.
  if([legacy containsObject:pair]||[desired containsObject:pair])continue;
  if(enable)for(NSDictionary *d in desired)if([src isEqual:d[hubHIDSrc]]||[dst isEqual:d[hubHIDDst]])return nil;
  [out addObject:pair];
 }
 if(enable)[out addObjectsFromArray:desired];
 return out;
}
// Apple's TN2450 API. Resolve symbols at runtime so an unavailable API
// produces a diagnostic instead of a launch-time failure on Monterey.
typedef CFTypeRef (*HubHIDCreate)(CFAllocatorRef);
typedef CFArrayRef (*HubHIDServices)(CFTypeRef);
typedef Boolean (*HubHIDConforms)(CFTypeRef,uint32_t,uint32_t);
typedef CFTypeRef (*HubHIDCopyProperty)(CFTypeRef,CFStringRef);
typedef Boolean (*HubHIDSetProperty)(CFTypeRef,CFStringRef,CFTypeRef);
static int hubDirectKeys(BOOL enable){
 @autoreleasepool {
  NSString *base=[NSHomeDirectory() stringByAppendingPathComponent:@"Library/Application Support/Family Hub"];
  if([NSFileManager.defaultManager fileExistsAtPath:[base stringByAppendingPathComponent:@"fn-disabled"]])enable=NO;
  NSString *state=@"error",*detail=@"API клавиатуры недоступен";
  NSUInteger found=0,verified=0,conflicts=0;
  void *lib=dlopen("/System/Library/Frameworks/IOKit.framework/IOKit",RTLD_LAZY|RTLD_LOCAL);
  if(lib){
   HubHIDCreate create=(HubHIDCreate)dlsym(lib,"IOHIDEventSystemClientCreateSimpleClient");
   HubHIDServices services=(HubHIDServices)dlsym(lib,"IOHIDEventSystemClientCopyServices");
   HubHIDConforms conforms=(HubHIDConforms)dlsym(lib,"IOHIDServiceClientConformsTo");
   HubHIDCopyProperty get=(HubHIDCopyProperty)dlsym(lib,"IOHIDServiceClientCopyProperty");
   HubHIDSetProperty set=(HubHIDSetProperty)dlsym(lib,"IOHIDServiceClientSetProperty");
   if(create&&services&&conforms&&get&&set){
    CFTypeRef client=create(kCFAllocatorDefault);
    CFArrayRef all=client?services(client):NULL;
    if(all){
     for(CFIndex i=0;i<CFArrayGetCount(all);i++){
      CFTypeRef service=CFArrayGetValueAtIndex(all,i);
      if(!conforms(service,1,6))continue;
      id built=CFBridgingRelease(get(service,CFSTR("Built-In")));
      id product=CFBridgingRelease(get(service,CFSTR("Product")));
      BOOL internal=([built respondsToSelector:@selector(boolValue)]&&[built boolValue])||
       ([product isKindOfClass:NSString.class]&&[product isEqualToString:@"Apple Internal Keyboard / Trackpad"]);
      if(!internal)continue;
      found++;
      id current=CFBridgingRelease(get(service,CFSTR("UserKeyMapping")));
      if(!current||current==NSNull.null)current=@[];
      NSArray *next=hubDirectMerge(current,enable);
      if(!next){conflicts++;continue;}
      if(![current isEqual:next]&&!set(service,CFSTR("UserKeyMapping"),(__bridge CFTypeRef)next))continue;
      id actual=CFBridgingRelease(get(service,CFSTR("UserKeyMapping")));
      if(!actual||actual==NSNull.null)actual=@[];
      if([actual isKindOfClass:NSArray.class]&&[actual count]==next.count&&[[NSSet setWithArray:actual] isEqualToSet:[NSSet setWithArray:next]])verified++;
     }
     CFRelease(all);
    }
    if(client)CFRelease(client);
    if(!found)detail=@"Не найдена встроенная HID-клавиатура";
    else if(conflicts)detail=@"Обнаружены сторонние назначения, они сохранены";
    else if(verified!=found)detail=@"macOS не подтвердила назначения на всех встроенных клавиатурах";
    else {state=enable?@"mapped":@"disabled";detail=enable?@"Прямые назначения F3/F4/F7 прочитаны обратно из HID-службы":@"Исходные назначения восстановлены";}
   }
   dlclose(lib);
  }
  NSDictionary *status=@{@"state":state,@"detail":detail,@"found":@(found),@"verified":@(verified),@"at":@((long long)NSDate.date.timeIntervalSince1970)};
  NSData *data=[NSJSONSerialization dataWithJSONObject:status options:0 error:NULL];
  [data writeToFile:[base stringByAppendingPathComponent:@"fn-direct-status.json"] options:NSDataWritingAtomic error:NULL];
  return [state isEqual:@"error"]?1:0;
 }
}
#endif
