package auth

import (
	"testing"
	"time"
)

func TestPairingCodeLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	p := NewPairing()
	code, exp, err := p.Issue(now, PairingTTL)
	if err != nil || len(code) != 9 || !exp.Equal(now.Add(PairingTTL)) {
		t.Fatalf("issue = %q %v %v", code, exp, err)
	}
	if !p.Consume("  "+code+" ", now.Add(time.Minute)) {
		t.Fatal("normalized code was not accepted")
	}
	if p.Consume(code, now.Add(time.Minute)) {
		t.Fatal("code was accepted twice")
	}
	code2, _, _ := p.Issue(now, PairingTTL)
	if p.Consume(code2, now.Add(PairingTTL+time.Second)) {
		t.Fatal("expired code accepted")
	}
	code3, _, _ := p.Issue(now, PairingTTL)
	code4, _, _ := p.Issue(now, PairingTTL)
	if p.Consume(code3, now) {
		t.Fatal("old code accepted after reissue")
	}
	if !p.Consume(code4, now) {
		t.Fatal("new code rejected")
	}
}
