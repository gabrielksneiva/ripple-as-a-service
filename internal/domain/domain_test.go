package domain

import "testing"

func TestSensitiveStringRedactsStringer(t *testing.T) {
	secret := SensitiveString("s████")
	if secret.Reveal() != "s████" {
		t.Fatalf("Reveal returned unexpected value")
	}
	if secret.String() != "[redacted]" {
		t.Fatalf("String must redact sensitive material")
	}
}
