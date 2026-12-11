#import "fn_remap.h"
#include <assert.h>
#include <stdio.h>
int main(void){@autoreleasepool{
    NSArray *desired=hubHIDDesired();
    assert(desired.count==8);
    assert([hubHIDParse(@"(null)") count]==0);
    assert(hubHIDParse(@"unexpected output")==nil);
    assert(hubHIDParse(@"UserKeyMapping: (null)").count==0);
    assert([hubHIDNumber(@"0xff0100000010") isEqual:@(0xff0100000010ULL)]);
    assert(hubHIDNumber(@"invalid")==nil);
    assert(hubHIDNumber(@"-1")==nil);
    NSArray *other=hubHIDParse(@"({HIDKeyboardModifierMappingSrc = 30064771299; HIDKeyboardModifierMappingDst = 30064771298;})");
    assert(other.count==1);
    NSArray *merged=hubHIDMerge(other,YES);
    assert(merged.count==9);
    assert([hubHIDMerge(merged,YES) isEqual:merged]);
    assert([hubHIDMerge(merged,NO) isEqual:other]);
    assert((hubHIDMerge(@[@{hubHIDSrc:@(0xff0100000010ULL),hubHIDDst:@(0x700000004ULL)}],YES)==nil));
    assert((hubHIDMerge(@[@{hubHIDSrc:@(0x700000005ULL),hubHIDDst:@(0x70000006dULL)}],YES)==nil));
    puts("Scoped HID mapping, conflict detection and undo tests passed");
}return 0;}
