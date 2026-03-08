// Package chain provides tamper-evident version integrity using the signed
// variant of chained hashes from gitlab.com/possumco/chainhash.
//
// Every versioned entity (IdentityVersion, AccountVersion, BucketVersion,
// LedgerEntry) stores a ChainToken — a compact, self-describing token that
// encodes a SHA-512 chain hash and an ECDSA signature. The chain for each
// entity starts from an empty prior hash and grows as new versions are created.
//
// This makes it computationally infeasible to silently alter historical records:
// any tampering breaks the hash chain and the signature verification.
package chain

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"strings"

	"gitlab.com/possumco/chainhash"
)

// EmptyPrior is the prior hash for the first record in a chain (genesis).
var EmptyPrior = []byte{}

// Manager holds the ECDSA key pair used to sign chain hashes.
// It is safe for concurrent use; the key is immutable after construction.
type Manager struct {
	keyTag  string
	privKey *ecdsa.PrivateKey
	pubKey  *ecdsa.PublicKey
}

// NewManager generates a fresh ECDSA P-256 key pair and returns a Manager.
// The keyTag identifies the key for multi-key rotation scenarios.
func NewManager(keyTag string) (*Manager, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("chain: generate key: %w", err)
	}
	return &Manager{
		keyTag:  keyTag,
		privKey: priv,
		pubKey:  &priv.PublicKey,
	}, nil
}

// NewManagerFromKey wraps an existing private key.
func NewManagerFromKey(keyTag string, priv *ecdsa.PrivateKey) *Manager {
	return &Manager{keyTag: keyTag, privKey: priv, pubKey: &priv.PublicKey}
}

// PublicKey returns the public key for external verification.
func (m *Manager) PublicKey() *ecdsa.PublicKey { return m.pubKey }

// KeyTag returns the tag string that identifies this key.
func (m *Manager) KeyTag() string { return m.keyTag }

// retriever returns a KeyRetriever that resolves only this manager's keyTag.
func (m *Manager) retriever() chainhash.KeyRetriever {
	pub := m.pubKey
	tag := m.keyTag
	return func(keyTag string) (*ecdsa.PublicKey, error) {
		if keyTag != tag {
			return nil, fmt.Errorf("chain: unknown key tag %q", keyTag)
		}
		return pub, nil
	}
}

// Seal creates a new chain token for a versioned entity record.
//
//   - data is the canonical serialisation of the record's content fields
//     (all fields that form the business fact, excluding the token itself).
//   - priorToken is the chain token from the previous version of the same entity,
//     or "" for the first version (genesis).
//
// The returned token is a compact opaque string safe for storage in a TEXT column.
func (m *Manager) Seal(data any, priorToken string) (string, error) {
	payload, err := json.Marshal(data)
	if err != nil {
		return "", fmt.Errorf("chain: marshal data: %w", err)
	}
	prior, err := m.tokenToHash(priorToken)
	if err != nil {
		return "", fmt.Errorf("chain: prior token: %w", err)
	}
	sh, err := chainhash.NewSigned(payload, prior, m.keyTag, m.privKey)
	if err != nil {
		return "", fmt.Errorf("chain: sign hash: %w", err)
	}
	token, err := sh.Encode()
	if err != nil {
		return "", fmt.Errorf("chain: encode token: %w", err)
	}
	return token, nil
}

// Verify checks that a chain token is valid for the given data and prior token.
// Returns false if the token is malformed, the signature is invalid, or the
// chain hash does not match.
func (m *Manager) Verify(data any, priorToken, token string) bool {
	if token == "" {
		return false
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return false
	}
	sh, err := chainhash.Decode(token)
	if err != nil {
		return false
	}
	prior, err := m.tokenToHash(priorToken)
	if err != nil {
		return false
	}
	return chainhash.VerifySigned(payload, prior, sh, m.retriever())
}

// tokenToHash extracts the ChainHash bytes from a prior token and verifies its
// ECDSA signature. For the genesis record (empty prior token) it returns
// EmptyPrior. Returns an error if the token cannot be decoded or if its
// signature does not verify — either case indicates tampering.
func (m *Manager) tokenToHash(token string) ([]byte, error) {
	if token == "" {
		return EmptyPrior, nil
	}
	sh, err := chainhash.Decode(token)
	if err != nil {
		return nil, fmt.Errorf("chain: decode prior token: %w", err)
	}
	// The signing input is header_b64.payload_b64 — the first two dot-separated
	// parts of the token (Encode() produces header.payload.sig).
	dot := strings.LastIndex(token, ".")
	if dot < 0 {
		return nil, fmt.Errorf("chain: malformed prior token")
	}
	sigInput := token[:dot]
	digest := sha512.Sum512([]byte(sigInput))
	pub, err := m.retriever()(sh.KeyTag)
	if err != nil {
		return nil, fmt.Errorf("chain: retrieve key for prior token: %w", err)
	}
	if !ecdsa.VerifyASN1(pub, digest[:], sh.Signature) {
		return nil, fmt.Errorf("chain: prior token signature invalid (tampering detected)")
	}
	return sh.ChainHash, nil
}
