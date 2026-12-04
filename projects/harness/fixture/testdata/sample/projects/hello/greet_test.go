package main

import "testing"

func TestGreet(t *testing.T) {
	if got := greet(""); got != "hello" {
		t.Errorf("greet(\"\") = %q, want hello", got)
	}
}
