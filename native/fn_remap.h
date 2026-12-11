#ifndef HUB_FN_REMAP_H
#define HUB_FN_REMAP_H
#import <Foundation/Foundation.h>

// Scope remaps to the built-in Apple keyboard. Never rewrite another
// keyboard's layout or unrelated UserKeyMapping entries.
static NSString *const hubHIDMatch=@"{\"Product\":\"Apple Internal Keyboard / Trackpad\"}";
static NSString *const hubHIDSrc=@"HIDKeyboardModifierMappingSrc";
static NSString *const hubHIDDst=@"HIDKeyboardModifierMappingDst";
static NSArray<NSDictionary *> *hubHIDDesired(void){
    // Apple vendor Mission Control, legacy Dashboard/Launchpad, Launchpad;
    // consumer rewind/previous track. Also support standard F-key mode.
    return @[
      @{hubHIDSrc:@(0xff0100000010ULL),hubHIDDst:@(0x70000006dULL)},
      @{hubHIDSrc:@(0x70000003cULL),hubHIDDst:@(0x70000006dULL)},
      @{hubHIDSrc:@(0xff0100000002ULL),hubHIDDst:@(0x70000006eULL)},
      @{hubHIDSrc:@(0xff0100000004ULL),hubHIDDst:@(0x70000006eULL)},
      @{hubHIDSrc:@(0x70000003dULL),hubHIDDst:@(0x70000006eULL)},
      @{hubHIDSrc:@(0xc000000b4ULL),hubHIDDst:@(0x70000006fULL)},
      @{hubHIDSrc:@(0xc000000b6ULL),hubHIDDst:@(0x70000006fULL)},
      @{hubHIDSrc:@(0x700000040ULL),hubHIDDst:@(0x70000006fULL)}
    ];
}
static NSData *hubHIDRun(NSArray<NSString *> *args){
    @try{
        NSTask *task=[NSTask new];task.launchPath=@"/usr/bin/hidutil";task.arguments=args;
        NSPipe *pipe=[NSPipe pipe];task.standardOutput=pipe;task.standardError=[NSFileHandle fileHandleWithNullDevice];
        [task launch];NSData *out=[pipe.fileHandleForReading readDataToEndOfFile];[task waitUntilExit];
        return task.terminationStatus==0?out:nil;
    }@catch(NSException *e){return nil;}
}
static NSArray<NSDictionary *> *hubHIDParse(NSString *s){
    if(!s)return nil;
    s=[s stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    if([s isEqualToString:@"(null)"]||[s isEqualToString:@"null"])return @[];
    id list=[NSPropertyListSerialization propertyListWithData:[s dataUsingEncoding:NSUTF8StringEncoding] options:NSPropertyListImmutable format:NULL error:NULL];
    if(![list isKindOfClass:NSArray.class])return nil;
    NSMutableArray *out=[NSMutableArray array];
    for(id item in list){
        if(![item isKindOfClass:NSDictionary.class]||[item count]!=2)return nil;
        id a=item[hubHIDSrc],b=item[hubHIDDst];
        if(![a respondsToSelector:@selector(longLongValue)]||![b respondsToSelector:@selector(longLongValue)])return nil;
        [out addObject:@{hubHIDSrc:@([a longLongValue]),hubHIDDst:@([b longLongValue])}];
    }
    return out;
}
static NSArray<NSDictionary *> *hubHIDRead(void){
    NSData *data=hubHIDRun(@[@"property",@"--matching",hubHIDMatch,@"--get",@"UserKeyMapping"]);
    return data?hubHIDParse([[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding]):nil;
}
static NSArray *hubHIDMerge(NSArray *current,BOOL enable){
    if(!current)return nil;
    NSArray *desired=hubHIDDesired();
    NSMutableArray *out=[NSMutableArray array];
    for(NSDictionary *item in current){
        BOOL owned=[desired containsObject:item];
        if(owned){if(enable)[out addObject:item];continue;}
        if(enable)for(NSDictionary *pair in desired){
            if([item[hubHIDSrc] isEqual:pair[hubHIDSrc]]||[item[hubHIDDst] isEqual:pair[hubHIDDst]])return nil;
        }
        [out addObject:item];
    }
    if(enable)for(NSDictionary *pair in desired)if(![out containsObject:pair])[out addObject:pair];
    return out;
}
static BOOL hubHIDSet(BOOL enable){
    NSArray *before=hubHIDRead(),*after=hubHIDMerge(before,enable);
    if(!after)return NO;
    if([before isEqual:after])return YES;
    NSData *json=[NSJSONSerialization dataWithJSONObject:@{@"UserKeyMapping":after} options:0 error:NULL];
    NSString *arg=[[NSString alloc] initWithData:json encoding:NSUTF8StringEncoding];
    if(!arg||!hubHIDRun(@[@"property",@"--matching",hubHIDMatch,@"--set",arg]))return NO;
    NSArray *actual=hubHIDRead();
    return actual&&actual.count==after.count&&[[NSSet setWithArray:actual] isEqualToSet:[NSSet setWithArray:after]];
}
#endif
