package main

import (
	"reflect"
	"testing"
)

func TestFillRows(t *testing.T) {
	for _, c := range []struct {
		natural []int
		want    [][]int
	}{
		{[]int{50}, [][]int{{310}}},
		{[]int{80, 60}, [][]int{{151, 151}}},                    // equal when that fits
		{[]int{90, 60, 120}, [][]int{{98, 68, 128}}},            // by name length when it doesn't
		{[]int{90, 60, 120, 80}, [][]int{{98, 68, 128}, {310}}}, // wraps
		{[]int{500, 60}, [][]int{{310}, {310}}},                 // a name wider than the sidebar
	} {
		if got := fillRows(c.natural, 310, 8); !reflect.DeepEqual(got, c.want) {
			t.Errorf("fillRows(%v) = %v, want %v", c.natural, got, c.want)
		}
	}
}
