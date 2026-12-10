package main

import (
	"strings"
	"testing"
)

func TestFindHubIdentity(t *testing.T){
	a:=strings.Repeat("A",40)
	b:=strings.Repeat("B",40)
	good:="  1) "+a+" \"Hub Local Signing\"\n     1 valid identities found\n"
	if got,e:=findHubIdentity(good);e!=nil||got!=a{t.Fatal(got,e)}
	if _,e:=findHubIdentity(good+"  2) "+b+" \"Hub Local Signing\"\n");e==nil{t.Fatal("ambiguous certificate")}
	if _,e:=findHubIdentity("  1) "+a+" \"Other Signing\"\n");e==nil{t.Fatal("wrong name")}
	if _,e:=findHubIdentity("  1) "+a+" \"Hub Local Signing\" (CSSMERR_TP_NOT_TRUSTED)\n");e==nil{t.Fatal("invalid identity")}
}
