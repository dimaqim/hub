package main

import (
	"strings"
	"testing"
)

func TestStableSigningPin(t *testing.T){
	a:=strings.Repeat("A",40)
	b:=strings.Repeat("B",40)
	for _,c:=range []struct{pin,previous,want string;fail bool}{
		{"","","",false},
		{a,"",a,false},
		{"",a,a,false},
		{strings.ToLower(a),a,a,false},
		{b,a,"",true},
		{"-",a,"",true},
		{"bad","","",true},
	}{
		got,e:=resolveSigningIdentity(c.pin,c.previous)
		if (e!=nil)!=c.fail||got!=c.want{t.Fatal(c,got,e)}
	}
	req,e:=certificateRequirement("local.familyhub.engine",a)
	if e!=nil||req!="identifier \"local.familyhub.engine\" and certificate leaf = H\""+a+"\""{t.Fatal(req,e)}
	if _,e=certificateRequirement("bad\" or true",a);e==nil{t.Fatal("accepted invalid identifier")}
	if _,e=certificateRequirement("local.familyhub.engine","-");e==nil{t.Fatal("accepted ad hoc identity")}
}
