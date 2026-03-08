package chain_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"strings"
	"testing"

	"gitlab.com/possumco/corebanking/chain"
)

func newManager(t *testing.T) *chain.Manager {
	t.Helper()
	m, err := chain.NewManager("test-key")
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	return m
}

func TestSealAndVerify_Genesis(t *testing.T) {
	m := newManager(t)
	data := map[string]any{"id": "abc", "name": "Alice"}

	token, err := m.Seal(data, "")
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if token == "" {
		t.Fatal("expected non-empty token")
	}
	if !m.Verify(data, "", token) {
		t.Error("Verify failed for valid genesis token")
	}
}

func TestSealAndVerify_Chain(t *testing.T) {
	m := newManager(t)
	data1 := map[string]any{"v": 1}
	data2 := map[string]any{"v": 2}

	tok1, err := m.Seal(data1, "")
	if err != nil {
		t.Fatalf("Seal v1: %v", err)
	}
	tok2, err := m.Seal(data2, tok1)
	if err != nil {
		t.Fatalf("Seal v2: %v", err)
	}

	if !m.Verify(data1, "", tok1) {
		t.Error("Verify v1 failed")
	}
	if !m.Verify(data2, tok1, tok2) {
		t.Error("Verify v2 failed")
	}
}

func TestVerify_WrongData(t *testing.T) {
	m := newManager(t)
	data := map[string]any{"id": "abc"}
	token, _ := m.Seal(data, "")

	tampered := map[string]any{"id": "xyz"}
	if m.Verify(tampered, "", token) {
		t.Error("Verify should fail for wrong data")
	}
}

func TestVerify_WrongPrior(t *testing.T) {
	m := newManager(t)
	data1 := map[string]any{"v": 1}
	data2 := map[string]any{"v": 2}
	data3 := map[string]any{"v": 3}

	tok1, _ := m.Seal(data1, "")
	tok2, _ := m.Seal(data2, tok1)
	tok3, _ := m.Seal(data3, tok2)

	// tok3 was sealed against tok2, not tok1.
	if m.Verify(data3, tok1, tok3) {
		t.Error("Verify should fail when priorToken is wrong")
	}
}

func TestVerify_EmptyToken(t *testing.T) {
	m := newManager(t)
	data := map[string]any{"id": "abc"}
	if m.Verify(data, "", "") {
		t.Error("Verify should fail for empty token")
	}
}

func TestSeal_TamperedPriorToken(t *testing.T) {
	m := newManager(t)
	data := map[string]any{"v": 1}
	tok, _ := m.Seal(data, "")

	// Corrupt the last character of the token (the signature part).
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3-part token, got %d parts", len(parts))
	}
	sig := []byte(parts[2])
	sig[len(sig)-1] ^= 0xFF
	tampered := parts[0] + "." + parts[1] + "." + string(sig)

	// Sealing with a tampered prior should fail.
	_, err := m.Seal(map[string]any{"v": 2}, tampered)
	if err == nil {
		t.Error("Seal with tampered prior token should return an error")
	}
}

func TestVerify_TamperedPriorToken(t *testing.T) {
	m := newManager(t)
	data1 := map[string]any{"v": 1}
	data2 := map[string]any{"v": 2}
	tok1, _ := m.Seal(data1, "")
	tok2, _ := m.Seal(data2, tok1)

	// Corrupt the prior token used in Verify.
	parts := strings.Split(tok1, ".")
	sig := []byte(parts[2])
	sig[0] ^= 0xFF
	tamperedPrior := parts[0] + "." + parts[1] + "." + string(sig)

	if m.Verify(data2, tamperedPrior, tok2) {
		t.Error("Verify should fail when prior token is tampered")
	}
}

func TestSeal_MalformedPriorToken(t *testing.T) {
	m := newManager(t)
	_, err := m.Seal(map[string]any{"v": 1}, "not-a-valid-token")
	if err == nil {
		t.Error("Seal with malformed prior token should fail")
	}
}

func TestNewManager_UniqueKeys(t *testing.T) {
	m1, _ := chain.NewManager("key1")
	m2, _ := chain.NewManager("key2")

	// Keys should be different.
	if m1.PublicKey() == m2.PublicKey() {
		t.Error("expected different key pairs")
	}
}

func TestNewManagerFromKey(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := chain.NewManagerFromKey("my-key", priv)
	if m.KeyTag() != "my-key" {
		t.Errorf("expected key tag 'my-key', got %q", m.KeyTag())
	}
	data := map[string]any{"x": 1}
	tok, err := m.Seal(data, "")
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if !m.Verify(data, "", tok) {
		t.Error("Verify failed")
	}
}

func TestKeyTag(t *testing.T) {
	m := newManager(t)
	if m.KeyTag() != "test-key" {
		t.Errorf("expected 'test-key', got %q", m.KeyTag())
	}
}

func TestPublicKey(t *testing.T) {
	m := newManager(t)
	if m.PublicKey() == nil {
		t.Error("expected non-nil public key")
	}
}

func TestSeal_CrossKeyVerify_Fails(t *testing.T) {
	m1 := newManager(t)
	m2 := newManager(t)
	data := map[string]any{"v": 1}

	// Token created by m1 cannot be used as prior by m2 (different key).
	tok, _ := m1.Seal(data, "")
	_, err := m2.Seal(map[string]any{"v": 2}, tok)
	if err == nil {
		t.Error("Seal with prior token from a different key should fail")
	}
}
