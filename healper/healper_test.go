package healper

import (
	"bytes"
	"testing"
)

func TestRandomuuid(t *testing.T) {
	
}

func TestMakeHashWithSaltAndVerifyHash(t *testing.T) {
	h1, err := MakeHashWithSalt("secret-123")
	if err != nil {
		t.Fatalf("MakeHashWithSalt: %v", err)
	}
	h2, err := MakeHashWithSalt("secret-123")
	if err != nil {
		t.Fatalf("MakeHashWithSalt second: %v", err)
	}
	if bytes.Equal(h1, h2) {
		t.Fatal("expected different salted hashes for the same secret")
	}
	if !VerifyHash(h1, "secret-123") {
		t.Fatal("expected VerifyHash to succeed for matching secret")
	}
	if VerifyHash(h1, "wrong-secret") {
		t.Fatal("expected VerifyHash to fail for wrong secret")
	}
	if VerifyHash([]byte("short"), "secret-123") {
		t.Fatal("expected VerifyHash to fail for malformed hash")
	}
}
