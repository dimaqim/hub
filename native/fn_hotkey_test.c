#include "fn_hotkey.h"
#include <assert.h>
#include <stdio.h>
int main(void){
 HubFnGesture s={0};
 assert(!hubFnUp(&s,100,42,false));
 hubFnDown(&s,100,42,false);assert(hubFnUp(&s,250,42,false));
 hubFnDown(&s,100,42,false);hubFnOtherInput(&s);assert(!hubFnUp(&s,250,42,false));
 hubFnDown(&s,100,42,true);assert(!hubFnUp(&s,250,42,false));
 hubFnDown(&s,100,42,false);assert(!hubFnUp(&s,250,43,false));
 hubFnDown(&s,100,0,false);assert(!hubFnUp(&s,250,42,false));
 hubFnDown(&s,100,42,false);assert(!hubFnUp(&s,1700,42,false));
 hubFnDown(&s,100,42,false);hubFnReset(&s);assert(!hubFnUp(&s,250,42,false));
 hubFnDown(&s,100,42,false);assert(!hubFnUp(&s,250,42,true));
 hubFnDown(&s,100,42,false);hubFnDown(&s,150,42,false);assert(hubFnUp(&s,250,42,false));
 assert(!hubFnUp(&s,251,42,false));
 puts("Fn standalone gesture tests passed");
 return 0;
}
