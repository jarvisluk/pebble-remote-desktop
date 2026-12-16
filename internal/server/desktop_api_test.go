package server

import "testing"

func floatPtr(v float64) *float64 { return &v }

func TestWSHIDMessageNormalizedCoordinates(t *testing.T) {
	ev, ok := (wsHIDMessage{Type: "mouse_move", X: floatPtr(0.5), Y: floatPtr(0.25)}).toUnifiedInput()
	if !ok {
		t.Fatalf("expected mouse_move to be valid")
	}
	if ev.NX == nil || ev.NY == nil || *ev.NX != 0.5 || *ev.NY != 0.25 {
		t.Fatalf("expected normalized NX=0.5, NY=0.25, got NX=%v NY=%v", ev.NX, ev.NY)
	}

	raw, ok := (wsHIDMessage{Type: "mouse_down", Button: "left", X: floatPtr(640), Y: floatPtr(360)}).toUnifiedInput()
	if !ok {
		t.Fatalf("expected mouse_down to be valid")
	}
	if raw.NX != nil || raw.NY != nil {
		t.Fatalf("expected raw pixel coordinates to keep NX/NY nil, got NX=%v NY=%v", raw.NX, raw.NY)
	}
}
