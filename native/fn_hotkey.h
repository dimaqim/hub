#ifndef HUB_FN_HOTKEY_H
#define HUB_FN_HOTKEY_H
#include <stdbool.h>
#include <stdint.h>

// Pure gesture state: only a physical standalone Fn tap is eligible.
// No other keys are stored, recorded or remapped.
typedef struct {
    bool down;
    bool cancelled;
    uint64_t start_ms;
    int target_pid;
} HubFnGesture;

static inline void hubFnReset(HubFnGesture *s) {
    *s=(HubFnGesture){0};
}
static inline void hubFnOtherInput(HubFnGesture *s) {
    if(s->down) s->cancelled=true;
}
static inline void hubFnDown(HubFnGesture *s,uint64_t now,int pid,bool otherModifiers) {
    if(s->down)return;
    s->down=true;s->cancelled=otherModifiers||pid<=0;s->start_ms=now;s->target_pid=pid;
}
static inline bool hubFnUp(HubFnGesture *s,uint64_t now,int pid,bool otherModifiers) {
    bool quit=s->down&&!s->cancelled&&!otherModifiers&&pid>0&&pid==s->target_pid&&
        now>=s->start_ms&&now-s->start_ms<=1500;
    hubFnReset(s);
    return quit;
}
#endif
