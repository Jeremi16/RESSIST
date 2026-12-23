package secretbox

import (
	"errors"
	"strings"
	"testing"
)

const keyA, keyB = "00000000000000000000000000000000000000000000000000000000000000aa", "00000000000000000000000000000000000000000000000000000000000000bb"

func TestSealAndOpen(t *testing.T) {
	t.Cleanup(func() { _ = Configure("") })
	if err := Configure(keyA); err != nil {
		t.Fatal(err)
	}
	a, _ := Seal("token")
	b, _ := Seal("token")
	if !IsSealed(a) || a == b || strings.Contains(a, "token") {
		t.Fatalf("sealed = %q, %q", a, b)
	}
	if got, err := Open(a); err != nil || got != "token" {
		t.Fatalf("open = %q, %v", got, err)
	}
	if got, err := Open("written before encryption"); err != nil || got != "written before encryption" {
		t.Fatalf("plain = %q, %v", got, err)
	}
	if got, _ := Seal(""); got != "" {
		t.Errorf("empty = %q", got)
	}
	for _, bad := range []string{Prefix, Prefix + "%%%", a[:len(a)-4] + "AAAA"} {
		if _, err := Open(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	_ = Configure(keyB)
	if _, err := Open(a); err == nil {
		t.Error("another key must not open the value")
	}
	_ = Configure("")
	if _, err := Open(a); !errors.Is(err, ErrNoKey) {
		t.Errorf("without key: %v", err)
	}
	if got, _ := Seal("x"); got != "x" || Enabled() {
		t.Errorf("disabled = %q", got)
	}
}

func TestConfigureRejectsBadKeys(t *testing.T) {
	for _, bad := range []string{"short", keyA[:62], "zz" + keyA[2:]} {
		if Configure(bad) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if Enabled() {
		t.Error("a rejected key must not be used")
	}
}
