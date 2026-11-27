package crypto

import (
	"bytes"
	"testing"
)

func TestEncryptDecrypt(t *testing.T) {
	key, err := DeriveKey(bytes.Repeat([]byte{1}, 32), "test")
	if err != nil {
		t.Fatal(err)
	}
	cipher, err := NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cipher.Encrypt([]byte(`{"api_token":"secret"}`))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := cipher.Decrypt(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != `{"api_token":"secret"}` {
		t.Fatalf("got %q", plain)
	}
}

func TestDecryptRejectsTampering(t *testing.T) {
	key := bytes.Repeat([]byte{2}, 32)
	cipher, err := NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := cipher.Encrypt([]byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(sealed)
	raw[len(raw)-1] ^= 0xff
	if _, err := cipher.Decrypt(string(raw)); err == nil {
		t.Fatal("expected authentication failure")
	}
}

func TestDeriveKeyIsContextSeparated(t *testing.T) {
	master := bytes.Repeat([]byte{3}, 32)
	a, err := DeriveKey(master, "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := DeriveKey(master, "b")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, b) {
		t.Fatal("different contexts produced the same key")
	}
}
