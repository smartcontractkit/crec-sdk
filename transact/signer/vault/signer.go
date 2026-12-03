package vault

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"

	vault "github.com/hashicorp/vault/api"

	"github.com/smartcontractkit/crec-sdk/transact/signer"
)

var _ signer.Signer = &Signer{}
var _ signer.RSAPublicKeyExporter = &Signer{}

// ErrSignerConfigIncomplete is returned when a required Vault signer parameter is missing.
var ErrSignerConfigIncomplete = errors.New("vaultUrl, token, mountPath, and key must be set")

// ErrVaultSignFailed is returned when the Vault Transit sign API call fails.
var ErrVaultSignFailed = errors.New("vault sign failed")

// ErrTrailingGarbageAfterPEM is returned when PEM decoding leaves non-whitespace trailing bytes.
var ErrTrailingGarbageAfterPEM = errors.New("trailing garbage bytes after PEM block")

// ErrNotValidRSAKey is returned when the public key is not a usable RSA key for modulus export.
var ErrNotValidRSAKey = errors.New("key is not a valid RSA key")

// KeyType represents the type of cryptographic key to create in Vault Transit.
type KeyType string

const (
	// KeyTypeRSA2048 creates a 2048-bit RSA key.
	KeyTypeRSA2048 KeyType = "rsa-2048"
	// KeyTypeRSA4096 creates a 4096-bit RSA key.
	KeyTypeRSA4096 KeyType = "rsa-4096"
	// KeyTypeECDSAP256 creates an ECDSA P-256 key.
	KeyTypeECDSAP256 KeyType = "ecdsa-p256"
	// KeyTypeECDSAP384 creates an ECDSA P-384 key.
	KeyTypeECDSAP384 KeyType = "ecdsa-p384"
	// KeyTypeECDSAP521 creates an ECDSA P-521 key.
	KeyTypeECDSAP521 KeyType = "ecdsa-p521"
)

// RSASignatureAlgorithm controls the RSA padding scheme used by Vault Transit.
type RSASignatureAlgorithm string

const (
	// RSASigAlgPKCS1v15 uses PKCS#1 v1.5 padding. This is the default and is
	// required by CREC RSA wallets.
	RSASigAlgPKCS1v15 RSASignatureAlgorithm = "pkcs1v15"
	// RSASigAlgPSS uses RSA-PSS padding. Use this only when the verifier
	// explicitly expects PSS.
	RSASigAlgPSS RSASignatureAlgorithm = "pss"
)

// Signer implements the signer.Signer interface using HashiCorp Vault Transit secrets engine.
type Signer struct {
	client          *vault.Client
	keyName         string
	mount           string
	rsaSigAlgorithm RSASignatureAlgorithm
	rsaPrehashed    bool

	keyTypeOnce sync.Once
	keyType     string
	keyTypeErr  error
}

// Option is a functional option for configuring the Signer
type Option func(*Signer)

// WithClient sets a custom Vault client (useful for testing)
func WithClient(client *vault.Client) Option {
	return func(s *Signer) {
		s.client = client
	}
}

// WithRSASignatureAlgorithm overrides the RSA padding scheme. The default is
// pkcs1v15, which is required by CREC RSA wallets. Use RSASigAlgPSS only when
// the verifier explicitly expects PSS padding.
func WithRSASignatureAlgorithm(alg RSASignatureAlgorithm) Option {
	return func(s *Signer) {
		s.rsaSigAlgorithm = alg
	}
}

// WithRSAPrehashed overrides whether the input to Sign is treated as a
// pre-hashed digest. The default is false, meaning Vault will hash the input
// with SHA-256 before signing. Set to true only when the input is already a
// SHA-256 digest and the verifier expects that digest to be signed directly.
func WithRSAPrehashed(prehashed bool) Option {
	return func(s *Signer) {
		s.rsaPrehashed = prehashed
	}
}

// NewSigner creates a new Vault Transit signer for the given key.
// vaultUrl, token, mountPath, and key must all be non-empty.
func NewSigner(vaultURL, token, mountPath, key string, opts ...Option) (*Signer, error) {
	if vaultURL == "" || token == "" || mountPath == "" || key == "" {
		return nil, ErrSignerConfigIncomplete
	}

	client, err := vault.NewClient(vault.DefaultConfig())
	if err != nil {
		return nil, err
	}

	if err := client.SetAddress(vaultURL); err != nil {
		return nil, fmt.Errorf("failed to set vault address: %w", err)
	}
	client.SetToken(token)

	s := &Signer{
		client:          client,
		keyName:         key,
		mount:           mountPath, // usually "transit"
		rsaSigAlgorithm: RSASigAlgPKCS1v15,
		rsaPrehashed:    false,
	}

	for _, opt := range opts {
		opt(s)
	}

	return s, nil
}

func (s *Signer) Sign(ctx context.Context, hash []byte) ([]byte, error) {
	// base64 encode the payload to sign
	b64 := base64.StdEncoding.EncodeToString(hash)

	// Build the request parameters. signature_algorithm and prehashed are
	// RSA-specific; for ECDSA we preserve the legacy behaviour (prehashed=true)
	// so non-RSA callers are unaffected by the RSA wallet compatibility fix.
	params := map[string]any{
		"input":                b64,
		"marshaling_algorithm": "asn1",
	}

	keyType, err := s.resolveKeyType()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrVaultSignFailed, err)
	}

	if strings.HasPrefix(keyType, "rsa") {
		params["signature_algorithm"] = string(s.rsaSigAlgorithm)
		params["prehashed"] = s.rsaPrehashed
	} else {
		params["prehashed"] = true
	}

	// call vault client to sign payload
	resp, err := s.client.Logical().WriteWithContext(
		ctx,
		fmt.Sprintf("%s/sign/%s", s.mount, s.keyName), params,
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrVaultSignFailed, err)
	}

	// pull the signature from the response
	sig, ok := resp.Data["signature"].(string)
	if !ok {
		return nil, errors.New("unexpected signature format")
	}

	// split the response into its three parts to strip the "vault:v1:" prefix
	parts := strings.SplitN(sig, ":", 3)
	if len(parts) != 3 {
		return nil, fmt.Errorf("invalid vault signature format: %s", sig)
	}

	// return the last part as bytes
	decoded, err := base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("failed to decode signature: %w (signature: %s)", err, parts[2])
	}
	return decoded, nil
}

// resolveKeyType fetches and caches the Vault key type on the first call.
// It is concurrency-safe via sync.Once and propagates errors so that Sign()
// can fail explicitly instead of silently falling back to the wrong padding.
func (s *Signer) resolveKeyType() (string, error) {
	s.keyTypeOnce.Do(func() {
		resp, err := s.client.Logical().Read(fmt.Sprintf("%s/keys/%s", s.mount, s.keyName))
		if err != nil {
			s.keyTypeErr = fmt.Errorf("failed to read key type from vault: %w", err)
			return
		}
		if resp == nil || resp.Data == nil {
			s.keyTypeErr = fmt.Errorf("key not found in vault: %s", s.keyName)
			return
		}
		kt, ok := resp.Data["type"].(string)
		if !ok {
			s.keyTypeErr = fmt.Errorf("key type not found in vault response for key: %s", s.keyName)
			return
		}
		s.keyType = kt
	})
	return s.keyType, s.keyTypeErr
}

// Public retrieves the public key from Vault for this signing key
func (s *Signer) Public() (interface{}, error) {
	// Get key information from Vault
	resp, err := s.client.Logical().Read(fmt.Sprintf("%s/keys/%s", s.mount, s.keyName))
	if err != nil {
		return nil, fmt.Errorf("failed to read key from vault: %w", err)
	}

	if resp == nil || resp.Data == nil {
		return nil, fmt.Errorf("key not found in vault: %s", s.keyName)
	}

	// Get the keys map which contains version information
	keys, ok := resp.Data["keys"].(map[string]interface{})
	if !ok {
		return nil, errors.New("unexpected keys format in vault response")
	}

	// Get the latest version by finding the maximum version number
	var maxVersion int
	var latestKeyInfo interface{}

	for versionStr, keyInfo := range keys {
		version, err := strconv.Atoi(versionStr)
		if err != nil {
			continue
		}
		if version > maxVersion {
			maxVersion = version
			latestKeyInfo = keyInfo
		}
	}

	var publicKeyPEM string
	if keyInfoMap, isMap := latestKeyInfo.(map[string]interface{}); isMap {
		if pubKey, exists := keyInfoMap["public_key"]; exists {
			if pubKeyStr, isString := pubKey.(string); isString {
				publicKeyPEM = pubKeyStr
			}
		}
	}

	if publicKeyPEM == "" {
		return nil, errors.New("public key not found in vault response")
	}

	// Parse the PEM-encoded public key
	block, rest := pem.Decode([]byte(publicKeyPEM))
	if block == nil {
		return nil, errors.New("failed to decode PEM block")
	}
	if len(bytes.TrimSpace(rest)) > 0 {
		return nil, ErrTrailingGarbageAfterPEM
	}

	// Parse the public key based on the key type
	keyType, ok := resp.Data["type"].(string)
	if !ok {
		return nil, errors.New("key type not found in vault response")
	}

	switch {
	case strings.HasPrefix(keyType, "rsa"):
		// Parse RSA public key
		pubKey, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse RSA public key: %w", err)
		}
		rsaPubKey, ok := pubKey.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("key is not an RSA public key")
		}
		return rsaPubKey, nil

	case strings.HasPrefix(keyType, "ecdsa"):
		// Parse ECDSA public key
		pubKey, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("failed to parse ECDSA public key: %w", err)
		}
		ecdsaPubKey, ok := pubKey.(*ecdsa.PublicKey)
		if !ok {
			return nil, errors.New("key is not an ECDSA public key")
		}
		return ecdsaPubKey, nil

	default:
		return nil, fmt.Errorf("unsupported key type: %s", keyType)
	}
}

// GetRSAModulus returns the hex-encoded modulus of the RSA public key.
func (s *Signer) GetRSAModulus() (string, error) {
	pubKey, err := s.Public()
	if err != nil {
		return "", fmt.Errorf("failed to get public key: %w", err)
	}

	rsaPubKey, ok := pubKey.(*rsa.PublicKey)
	if !ok || rsaPubKey == nil || rsaPubKey.N == nil {
		return "", ErrNotValidRSAKey
	}

	return hex.EncodeToString(rsaPubKey.N.Bytes()), nil
}

// GetRSAPublicExponent returns the hex-encoded public exponent E of the RSA public key.
// For the standard exponent 65537, returns "010001".
func (s *Signer) GetRSAPublicExponent() (string, error) {
	pubKey, err := s.Public()
	if err != nil {
		return "", fmt.Errorf("failed to get public key: %w", err)
	}

	rsaPubKey, ok := pubKey.(*rsa.PublicKey)
	if !ok || rsaPubKey == nil || rsaPubKey.N == nil {
		return "", ErrNotValidRSAKey
	}

	return hex.EncodeToString(big.NewInt(int64(rsaPubKey.E)).Bytes()), nil
}

// RSAPublicKey returns the public components of this signer's RSA key in the
// hex-encoded string format used by the CREC platform.
// Implements signer.RSAPublicKeyExporter.
func (s *Signer) RSAPublicKey() (signer.RSAPublicKeyInfo, error) {
	n, err := s.GetRSAModulus()
	if err != nil {
		return signer.RSAPublicKeyInfo{}, err
	}
	e, err := s.GetRSAPublicExponent()
	if err != nil {
		return signer.RSAPublicKeyInfo{}, err
	}
	return signer.RSAPublicKeyInfo{E: e, N: n}, nil
}

// KeyCreationResult contains information about a newly created key in Vault.
type KeyCreationResult struct {
	KeyName   string
	KeyType   KeyType
	PublicKey interface{}
	Modulus   string // For RSA keys only, hex-encoded modulus
}

// CreateKey creates a new cryptographic key in the Vault Transit secrets engine.
func (s *Signer) CreateKey(keyName string, keyType KeyType) (*KeyCreationResult, error) {
	// Create the key in Vault
	_, err := s.client.Logical().Write(
		fmt.Sprintf("%s/keys/%s", s.mount, keyName), map[string]interface{}{
			"type": string(keyType),
		},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create key in vault: %w", err)
	}

	// Create a temporary signer to get the public key.
	tempSigner := &Signer{
		client:          s.client,
		keyName:         keyName,
		mount:           s.mount,
		rsaSigAlgorithm: RSASigAlgPKCS1v15,
		rsaPrehashed:    false,
	}

	// Get the public key
	pubKey, err := tempSigner.Public()
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve created public key: %w", err)
	}

	result := &KeyCreationResult{
		KeyName:   keyName,
		KeyType:   keyType,
		PublicKey: pubKey,
	}

	// Extract modulus for RSA keys
	if rsaPubKey, ok := pubKey.(*rsa.PublicKey); ok && rsaPubKey != nil && rsaPubKey.N != nil {
		result.Modulus = hex.EncodeToString(rsaPubKey.N.Bytes())
	}

	return result, nil
}

// CreateKeyInVault creates a new key in Vault Transit without needing an existing signer instance.
func CreateKeyInVault(vaultURL, token, mountPath, keyName string, keyType KeyType) (*KeyCreationResult, error) {
	// Create a temporary signer for key creation
	tempSigner, err := NewSigner(vaultURL, token, mountPath, "dummy")
	if err != nil {
		return nil, fmt.Errorf("failed to create vault client: %w", err)
	}

	return tempSigner.CreateKey(keyName, keyType)
}
