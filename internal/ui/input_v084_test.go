package ui

import "testing"

func TestResolveSwapABExternalPadDoesNotInheritHandheldSwap(t *testing.T) {
	// Built-in InputPlumber positional pad on RG353V keeps Nintendo swapAB=true.
	if !ResolveSwapAB("auto", "Anbernic RG353V", []string{"InputPlumber GameController"}, []string{"0300,InputPlumber GameController,a:b0,b:b1,x:b3,y:b2,"}) {
		t.Fatal("expected built-in InputPlumber pad on RG353V to keep swapAB=true")
	}
	// External Xbox Series Controller selected as P1 must NOT inherit RG353V swapAB=true.
	if ResolveSwapAB("auto", "Anbernic RG353V", []string{"Xbox Series Controller"}, []string{"0300f5a35e040000120b000011050000,Xbox Series Controller,a:b0,b:b1,x:b2,y:b3,"}) {
		t.Fatal("expected external Xbox controller to use swapAB=false in auto mode")
	}
}
