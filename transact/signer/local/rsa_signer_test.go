package local

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"reflect"
	"testing"

	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

func TestNewRSASigner_NilKey(t *testing.T) {
	_, err := NewRSASigner(nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "privateKey must not be nil")
}

func TestNewRSASigner_NilN(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	key.N = nil
	_, err = NewRSASigner(key)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil modulus")
}

func TestNewRSASigner_NilD(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	key.D = nil
	_, err = NewRSASigner(key)
	require.Error(t, err)
	require.Contains(t, err.Error(), "nil private exponent")
}

func TestNewRSASigner_InvalidE(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	key.E = 0
	_, err = NewRSASigner(key)
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid public exponent")
}

func TestNewRSASigner_KeyTooSmall(t *testing.T) {
	// Bypass GenerateRSAKey's guard by using stdlib directly.
	key, err := rsa.GenerateKey(rand.Reader, 1024) //nolint:gosec // G403: undersized key is the point of this test
	require.NoError(t, err)
	_, err = NewRSASigner(key)
	require.Error(t, err)
	require.Contains(t, err.Error(), "at least 2048 bits")
}

func TestRSASigner_Sign_Basic(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	// Use keccak256 hash (matches EIP-712 usage)
	hash := ethcrypto.Keccak256([]byte("test message"))

	sig, err := signer.Sign(context.Background(), hash)
	require.NoError(t, err)
	require.NotEmpty(t, sig)

	digest := sha256.Sum256(hash)
	err = rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig)
	require.NoError(t, err)
}

func TestRSASigner_Sign_Deterministic(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	hash := ethcrypto.Keccak256([]byte("test message"))

	sig1, err := signer.Sign(context.Background(), hash)
	require.NoError(t, err)

	sig2, err := signer.Sign(context.Background(), hash)
	require.NoError(t, err)

	// Signatures must be identical (deterministic)
	require.Equal(t, sig1, sig2)

	digest := sha256.Sum256(hash)
	err = rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig1)
	require.NoError(t, err)
}

func TestRSASigner_Sign_AcceptsArbitraryInputLength(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	short := []byte("short")
	sig, err := signer.Sign(context.Background(), short)
	require.NoError(t, err)
	require.NotEmpty(t, sig)

	digest := sha256.Sum256(short)
	err = rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig)
	require.NoError(t, err)
}

func TestRSASigner_GetRSAModulus(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	modulus, err := signer.GetRSAModulus()
	require.NoError(t, err)
	expected := hex.EncodeToString(key.N.Bytes())
	require.Equal(t, expected, modulus)

	// Verify it's valid hex
	_, err = hex.DecodeString(modulus)
	require.NoError(t, err)
}

func TestRSASigner_GetRSAModulus_AfterDestroy(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	signer, err := NewRSASigner(key)
	require.NoError(t, err)
	signer.Destroy()
	_, err = signer.GetRSAModulus()
	require.ErrorContains(t, err, "destroyed")
}

func TestRSASigner_GetRSAPublicExponent(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	exponent, err := signer.GetRSAPublicExponent()
	require.NoError(t, err)

	// Standard RSA exponent 65537 = 0x010001
	expected := hex.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes())
	require.Equal(t, expected, exponent)
	require.Equal(t, "010001", exponent)
}

func TestRSASigner_GetRSAPublicExponent_AfterDestroy(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	signer, err := NewRSASigner(key)
	require.NoError(t, err)
	signer.Destroy()
	_, err = signer.GetRSAPublicExponent()
	require.ErrorContains(t, err, "destroyed")
}

func TestRSASigner_ImplementsSigner(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)
	require.NotNil(t, signer)
}

func TestGenerateRSAKey_ValidBits(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	require.Equal(t, 2048, key.N.BitLen())
}

func TestGenerateRSAKey_InvalidBits(t *testing.T) {
	// SDK enforces a minimum of 2048 bits regardless of runtime behaviour.
	_, err := GenerateRSAKey(1024)
	require.Error(t, err)
	require.Contains(t, err.Error(), "at least 2048 bits")
}

func TestRSASigner_PublicKey(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	pub, err := signer.PublicKey()
	require.NoError(t, err)

	// Value equality: N and E must match the original key.
	require.Equal(t, key.N, pub.N)
	require.Equal(t, key.E, pub.E)

	// Defensive copy: mutating the returned key must not affect the signer.
	pub.N.SetInt64(0)
	pub2, err := signer.PublicKey()
	require.NoError(t, err)
	require.NotEqual(t, int64(0), pub2.N.Int64(), "signer internal key was mutated through returned PublicKey")
}

func TestRSASigner_PublicKey_AfterDestroy(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	signer, err := NewRSASigner(key)
	require.NoError(t, err)
	signer.Destroy()
	_, err = signer.PublicKey()
	require.ErrorContains(t, err, "destroyed")
}

func TestRSASigner_RSAPublicKey(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	info, err := signer.RSAPublicKey()
	require.NoError(t, err)

	// E and N must be non-empty and match the individual helpers.
	expectedN, err := signer.GetRSAModulus()
	require.NoError(t, err)
	expectedE, err := signer.GetRSAPublicExponent()
	require.NoError(t, err)

	require.Equal(t, expectedN, info.N)
	require.Equal(t, expectedE, info.E)
	require.Equal(t, "010001", info.E) // standard exponent 65537
}

func TestRSASigner_RSAPublicKey_AfterDestroy(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	signer, err := NewRSASigner(key)
	require.NoError(t, err)
	signer.Destroy()
	_, err = signer.RSAPublicKey()
	require.ErrorContains(t, err, "destroyed")
}

func TestRSASigner_ImplementsRSAPublicKeyExporter(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)
	s, err := NewRSASigner(key)
	require.NoError(t, err)
	// The compile-time var _ signerPkg.RSAPublicKeyExporter = &RSASigner{} in
	// rsa_signer.go already enforces this; confirm the method is callable here.
	_, err = s.RSAPublicKey()
	require.NoError(t, err)
}

func TestRSASigner_Destroy(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	signer.Destroy()

	// Sign must fail after Destroy.
	_, err = signer.Sign(context.Background(), []byte("anything"))
	require.Error(t, err)
}

func TestRSASigner_Destroy_ClearsKeyMaterial(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	// Hold references to the big.Int fields before handing the key to the signer
	// so we can observe that they were zeroed.
	d := key.D
	p0 := key.Primes[0]

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	signer.Destroy()

	require.Equal(t, int64(0), d.Int64(), "private exponent D was not zeroed")
	require.Equal(t, int64(0), p0.Int64(), "prime P was not zeroed")
}

func TestRSASigner_Destroy_OverwritesBackingWords(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	dWords := key.D.Bits()
	pWords := key.Primes[0].Bits()
	require.NotEmpty(t, dWords)
	require.NotEmpty(t, pWords)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	signer.Destroy()

	for _, w := range dWords {
		require.Equal(t, big.Word(0), w, "D backing words were not overwritten")
	}
	for _, w := range pWords {
		require.Equal(t, big.Word(0), w, "prime backing words were not overwritten")
	}
}

func TestRSASigner_Destroy_ClearsDeprecatedCRTValues(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	coeff := big.NewInt(0x123456)
	exp := big.NewInt(0xabcdef)
	r := big.NewInt(0x654321)
	setDeprecatedCRTValuesForTest(t, &key.Precomputed, coeff, exp, r)

	coeffWords := coeff.Bits()
	expWords := exp.Bits()
	rWords := r.Bits()
	require.NotEmpty(t, coeffWords)
	require.NotEmpty(t, expWords)
	require.NotEmpty(t, rWords)

	signer.Destroy()

	requireDeprecatedCRTValuesClearedForTest(t, &key.Precomputed)

	for _, w := range coeffWords {
		require.Equal(t, big.Word(0), w, "CRT coeff backing words were not overwritten")
	}
	for _, w := range expWords {
		require.Equal(t, big.Word(0), w, "CRT exp backing words were not overwritten")
	}
	for _, w := range rWords {
		require.Equal(t, big.Word(0), w, "CRT R backing words were not overwritten")
	}
}

func setDeprecatedCRTValuesForTest(t *testing.T, precomputed *rsa.PrecomputedValues, coeff, exp, r *big.Int) {
	t.Helper()

	field := reflect.ValueOf(precomputed).Elem().FieldByName("CRTValues")
	if !field.IsValid() {
		t.Skip("crypto/rsa PrecomputedValues no longer has CRTValues field")
	}
	require.Equal(t, reflect.Slice, field.Kind())
	require.True(t, field.CanSet())

	values := reflect.MakeSlice(field.Type(), 1, 1)
	crtValue := values.Index(0)
	setDeprecatedCRTValueBigIntFieldForTest(t, crtValue, "Coeff", coeff)
	setDeprecatedCRTValueBigIntFieldForTest(t, crtValue, "Exp", exp)
	setDeprecatedCRTValueBigIntFieldForTest(t, crtValue, "R", r)
	field.Set(values)
}

func setDeprecatedCRTValueBigIntFieldForTest(t *testing.T, crtValue reflect.Value, fieldName string, value *big.Int) {
	t.Helper()

	field := crtValue.FieldByName(fieldName)
	require.True(t, field.IsValid())
	require.True(t, field.CanSet())
	field.Set(reflect.ValueOf(value))
}

func requireDeprecatedCRTValuesClearedForTest(t *testing.T, precomputed *rsa.PrecomputedValues) {
	t.Helper()

	field := reflect.ValueOf(precomputed).Elem().FieldByName("CRTValues")
	if !field.IsValid() {
		return
	}
	require.Equal(t, reflect.Slice, field.Kind())
	require.Zero(t, field.Len())
}

func TestRSASigner_Destroy_Idempotent(t *testing.T) {
	key, err := GenerateRSAKey(2048)
	require.NoError(t, err)

	signer, err := NewRSASigner(key)
	require.NoError(t, err)

	// Calling Destroy twice must not panic.
	signer.Destroy()
	signer.Destroy()
}
