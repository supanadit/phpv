package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestNewHasher_SHA256(t *testing.T) {
	h, err := newHasher("sha256")
	if err != nil {
		t.Fatalf("newHasher(sha256) returned error: %v", err)
	}
	if h == nil {
		t.Fatal("newHasher(sha256) returned nil")
	}
}

func TestNewHasher_CaseInsensitive(t *testing.T) {
	h, err := newHasher("SHA256")
	if err != nil {
		t.Fatalf("newHasher(SHA256) returned error: %v", err)
	}
	if h == nil {
		t.Fatal("newHasher(SHA256) returned nil")
	}
}

func TestNewHasher_UnsupportedType(t *testing.T) {
	h, err := newHasher("md5")
	if err == nil {
		t.Fatal("newHasher(md5) expected error, got nil")
	}
	if h != nil {
		t.Fatalf("newHasher(md5) returned non-nil hasher: %v", h)
	}
}

func TestNewHasher_EmptyType(t *testing.T) {
	h, err := newHasher("")
	if err == nil {
		t.Fatal("newHasher(\"\") expected error, got nil")
	}
	if h != nil {
		t.Fatalf("newHasher(\"\") returned non-nil hasher: %v", h)
	}
}

func TestNewHasher_MatchesCryptoSHA256(t *testing.T) {
	got, err := newHasher("sha256")
	if err != nil {
		t.Fatalf("newHasher(sha256) returned error: %v", err)
	}
	got.Write([]byte("hello world"))
	want := sha256.Sum256([]byte("hello world"))
	if hex.EncodeToString(got.Sum(nil)) != hex.EncodeToString(want[:]) {
		t.Fatalf("newHasher result does not match crypto/sha256")
	}
}
