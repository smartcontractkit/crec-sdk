package local

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"reflect"

	signerPkg "github.com/smartcontractkit/crec-sdk/transact/signer"
)

// minRSAKeyBits is the minimum RSA key size accepted by the SDK.
// Keys smaller than this are rejected as cryptographically inadequate.
const minRSAKeyBits = 2048

var _ signerPkg.Signer = &RSASigner{}
var _ signerPkg.RSAPublicKeyExporter = &RSASigner{}

// RSASigner is an in-memory RSA signer for development and testing.
// It produces PKCS#1 v1.5 signatures with SHA-256 — deterministic and
// compatible with CREC RSA wallets and certification test infrastructure.
//
// The input to Sign is hashed with SHA-256 before signing, matching the
// behaviour of the Vault RSA signer with prehashed=false. Signatures from
// both signers are interchangeable and compatible with RSA wallets.
// Use WithRSASignatureAlgorithm(RSASigAlgPSS) on the Vault signer only when
// the verifier explicitly expects PSS padding.
type RSASigner struct {
	privateKey *rsa.PrivateKey
}

// NewRSASigner creates an RSASigner from an existing *rsa.PrivateKey.
// Returns an error if the key is nil, structurally incomplete, too small
// (< minRSAKeyBits bits), or fails internal consistency checks.
func NewRSASigner(privateKey *rsa.PrivateKey) (*RSASigner, error) {
	if err := validateRSAKey(privateKey); err != nil {
		return nil, err
	}
	return &RSASigner{privateKey: privateKey}, nil
}

// GenerateRSAKey generates a new RSA private key of the given bit size.
// Typical values are 2048 or 4096. Returns an error if bits < minRSAKeyBits.
func GenerateRSAKey(bits int) (*rsa.PrivateKey, error) {
	if bits < minRSAKeyBits {
		return nil, fmt.Errorf("RSA key size must be at least %d bits, got %d", minRSAKeyBits, bits)
	}
	return rsa.GenerateKey(rand.Reader, bits)
}

// validateRSAKey checks that key is non-nil, structurally complete, meets the
// minimum key-size requirement, and passes the crypto/rsa internal consistency check.
func validateRSAKey(key *rsa.PrivateKey) error {
	if key == nil {
		return errors.New("privateKey must not be nil")
	}
	if key.N == nil {
		return errors.New("privateKey has nil modulus (N)")
	}
	if key.D == nil {
		return errors.New("privateKey has nil private exponent (D)")
	}
	if key.E <= 0 {
		return fmt.Errorf("privateKey has invalid public exponent (E=%d)", key.E)
	}
	if key.N.BitLen() < minRSAKeyBits {
		return fmt.Errorf("RSA key size must be at least %d bits, got %d", minRSAKeyBits, key.N.BitLen())
	}
	if err := key.Validate(); err != nil {
		return fmt.Errorf("privateKey failed consistency check: %w", err)
	}
	return nil
}

// Sign signs a message using PKCS#1 v1.5 with SHA-256. The input is treated
// as raw bytes; it is hashed with SHA-256 before signing, matching the
// behaviour of the Vault RSA signer with prehashed=false. This makes
// signatures from both signers interchangeable and compatible with CREC RSA
// wallets. Signatures are deterministic (no randomness in PKCS#1 v1.5).
func (s *RSASigner) Sign(_ context.Context, hash []byte) ([]byte, error) {
	if s.privateKey == nil {
		return nil, errors.New("signer has been destroyed")
	}
	digest := sha256.Sum256(hash)
	return rsa.SignPKCS1v15(rand.Reader, s.privateKey, crypto.SHA256, digest[:])
}

// PublicKey returns a defensive copy of the RSA public key so that callers
// cannot mutate the signer's internal key state.
// Returns an error if the signer has been destroyed.
func (s *RSASigner) PublicKey() (*rsa.PublicKey, error) {
	if s.privateKey == nil {
		return nil, errors.New("signer has been destroyed")
	}
	return &rsa.PublicKey{
		N: new(big.Int).Set(s.privateKey.N),
		E: s.privateKey.E,
	}, nil
}

// GetRSAModulus returns the hex-encoded modulus N of the public key.
// Returns an error if the signer has been destroyed.
func (s *RSASigner) GetRSAModulus() (string, error) {
	if s.privateKey == nil {
		return "", errors.New("signer has been destroyed")
	}
	return hex.EncodeToString(s.privateKey.N.Bytes()), nil
}

// GetRSAPublicExponent returns the hex-encoded public exponent E.
// For the standard exponent 65537, returns "010001".
// Returns an error if the signer has been destroyed.
func (s *RSASigner) GetRSAPublicExponent() (string, error) {
	if s.privateKey == nil {
		return "", errors.New("signer has been destroyed")
	}
	return hex.EncodeToString(big.NewInt(int64(s.privateKey.PublicKey.E)).Bytes()), nil
}

// RSAPublicKey returns the public components of this signer's RSA key in the
// hex-encoded string format used by the CREC platform.
// Implements signer.RSAPublicKeyExporter.
func (s *RSASigner) RSAPublicKey() (signerPkg.RSAPublicKeyInfo, error) {
	n, err := s.GetRSAModulus()
	if err != nil {
		return signerPkg.RSAPublicKeyInfo{}, err
	}
	e, err := s.GetRSAPublicExponent()
	if err != nil {
		return signerPkg.RSAPublicKeyInfo{}, err
	}
	return signerPkg.RSAPublicKeyInfo{E: e, N: n}, nil
}

// Destroy performs a best-effort in-memory wipe of the private key material:
// it zeroes D, each prime, and the CRT precomputed values, then nils the
// private key reference so future Sign calls return an error.
//
// Note: Go's garbage collector and runtime do not guarantee that key material
// is fully erased from memory; copies may exist in other locations due to GC
// movement or past assignments. Destroy reduces exposure but is not a
// cryptographic-strength zeroisation.
func (s *RSASigner) Destroy() {
	if s.privateKey == nil {
		return
	}

	zeroBigInt(s.privateKey.D)
	s.privateKey.D = nil

	for i, p := range s.privateKey.Primes {
		zeroBigInt(p)
		s.privateKey.Primes[i] = nil
	}

	// Precomputed.CRTValues is deprecated by crypto/rsa and should not be
	// referenced directly. Wipe it via reflection for legacy/multi-prime keys
	// that may still carry those values.
	zeroDeprecatedRSACRTValues(&s.privateKey.Precomputed)

	zeroBigInt(s.privateKey.Precomputed.Dp)
	s.privateKey.Precomputed.Dp = nil
	zeroBigInt(s.privateKey.Precomputed.Dq)
	s.privateKey.Precomputed.Dq = nil
	zeroBigInt(s.privateKey.Precomputed.Qinv)
	s.privateKey.Precomputed.Qinv = nil

	zeroBigInt(s.privateKey.N)
	s.privateKey.N = nil

	s.privateKey = nil
}

// zeroBigInt overwrites the backing words of x before resetting it.
// This is best-effort: Go's GC and escape analysis may leave copies elsewhere.
func zeroBigInt(x *big.Int) {
	if x == nil {
		return
	}
	words := x.Bits()
	for i := range words {
		words[i] = 0
	}
	x.SetInt64(0)
}

// zeroDeprecatedRSACRTValues wipes rsa.PrecomputedValues.CRTValues without a
// compile-time reference to the deprecated field.
//
// The field was deprecated in Go 1.21, but may still be populated for backward
// compatibility by older or multi-prime RSA keys.
func zeroDeprecatedRSACRTValues(precomputed *rsa.PrecomputedValues) {
	if precomputed == nil {
		return
	}

	values := reflect.ValueOf(precomputed).Elem().FieldByName("CRTValues")
	if !values.IsValid() || values.Kind() != reflect.Slice {
		return
	}

	for i := 0; i < values.Len(); i++ {
		crtValue := values.Index(i)
		zeroBigIntReflectField(crtValue, "Coeff")
		zeroBigIntReflectField(crtValue, "Exp")
		zeroBigIntReflectField(crtValue, "R")
	}

	if values.CanSet() {
		values.Set(reflect.Zero(values.Type()))
	}
}

func zeroBigIntReflectField(parent reflect.Value, fieldName string) {
	if !parent.IsValid() {
		return
	}
	if parent.Kind() == reflect.Pointer {
		if parent.IsNil() {
			return
		}
		parent = parent.Elem()
	}
	if parent.Kind() != reflect.Struct {
		return
	}

	field := parent.FieldByName(fieldName)
	if !field.IsValid() || field.Kind() != reflect.Pointer || field.IsNil() || !field.CanInterface() {
		return
	}

	x, ok := field.Interface().(*big.Int)
	if !ok {
		return
	}

	zeroBigInt(x)
	if field.CanSet() {
		field.Set(reflect.Zero(field.Type()))
	}
}
