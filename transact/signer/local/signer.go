package local

import (
	"context"
	"crypto/ecdsa"

	"github.com/ethereum/go-ethereum/crypto"

	"github.com/smartcontractkit/crec-sdk/transact/signer"
)

var _ signer.Signer = &Signer{}

type Signer struct {
	privateKey *ecdsa.PrivateKey
}

func NewSigner(privateKey *ecdsa.PrivateKey) *Signer {
	return &Signer{
		privateKey: privateKey,
	}
}

func (s *Signer) Sign(_ context.Context, hash []byte) ([]byte, error) {
	sig, err := crypto.Sign(hash, s.privateKey)
	if err != nil {
		return nil, err
	}
	if sig[64] <= 1 {
		sig[64] += 27 // Adjust the signature to be in the ethereum form
	}
	return sig, nil
}

// Destroy clears the signer's private key reference.
// Note that Go's supported ECDSA APIs no longer expose mutable scalar internals,
// so complete zeroization cannot be guaranteed.
func (s *Signer) Destroy() {
	s.privateKey = nil
}
