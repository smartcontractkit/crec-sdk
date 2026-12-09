package eip712

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/crec-sdk/transact/signer"
)

// adminAuthorizationVectors mirrors the JSON published by chainlink-smart-accounts
// at test-vectors/admin_authorization_vectors.json, generated from the contracts
// with script/GenerateAdminAuthorizationVectors.s.sol. Replaying them in SDK CI
// proves the SDK and the contracts agree on the authorization encoding: the
// digest each vector carries is the contract-computed one.
type adminAuthorizationVectors struct {
	Description string `json:"description"`
	Domain      struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"domain"`
	Vectors []struct {
		Capability    string         `json:"capability"`
		Family        string         `json:"family"`
		EIP712Type    string         `json:"eip712_type"`
		WalletAddress string         `json:"wallet_address"`
		ChainID       string         `json:"chain_id"`
		Arguments     map[string]any `json:"arguments"`
		OpID          string         `json:"op_id"`
		Deadline      string         `json:"deadline"`
		StructHash    string         `json:"struct_hash"`
		Digest        string         `json:"digest"`
		Signature     string         `json:"signature"`
		SignerAddress string         `json:"signer_address"`
		SigningKey    string         `json:"signing_key"`
	} `json:"vectors"`
}

func TestAdminAuthorizationContractVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/admin_authorization_vectors.json")
	require.NoError(t, err)

	var vectors adminAuthorizationVectors
	require.NoError(t, json.Unmarshal(raw, &vectors))
	require.NotEmpty(t, vectors.Vectors, "test vectors must not be empty")

	// The SDK's domain constants are the contracts' CLLSmartAccount domain.
	assert.Equal(t, vectors.Domain.Name, "CLLSmartAccount")
	assert.Equal(t, vectors.Domain.Version, "1")

	for i, v := range vectors.Vectors {
		name := fmt.Sprintf("%d-%s-%s", i, v.Capability, v.WalletAddress)
		t.Run(name, func(t *testing.T) {
			opID, ok := new(big.Int).SetString(v.OpID, 10)
			require.True(t, ok, "op_id must be a decimal integer")
			deadline, ok := new(big.Int).SetString(v.Deadline, 10)
			require.True(t, ok, "deadline must be a decimal integer")
			chainID, ok := new(big.Int).SetString(v.ChainID, 10)
			require.True(t, ok, "chain_id must be a decimal integer")

			auth := &AdminAuthorization{
				EIP712Type: v.EIP712Type,
				Arguments:  v.Arguments,
				OpID:       opID,
				Deadline:   deadline,
			}
			typedData, err := auth.typedData(common.HexToAddress(v.WalletAddress), chainID)
			require.NoError(t, err)

			// Struct hash agreement.
			primaryType, fields, err := ParseEIP712Type(v.EIP712Type)
			require.NoError(t, err)
			require.Equal(t, typedData.PrimaryType, primaryType)
			structHash, err := typedData.HashStruct(primaryType, typedData.Message)
			require.NoError(t, err)
			assert.Equal(t, v.StructHash, "0x"+common.Bytes2Hex(structHash),
				"struct hash mismatch for fields %v", fields)

			// Full domain-bound digest agreement.
			digest, _, err := apitypes.TypedDataAndHash(*typedData)
			require.NoError(t, err)
			assert.Equal(t, v.Digest, "0x"+common.Bytes2Hex(digest), "digest mismatch")

			// Signing the digest with the vector key reproduces the vector
			// signature and recovers the vector signer address.
			key, err := crypto.HexToECDSA(v.SigningKey[2:])
			require.NoError(t, err)
			sig, err := crypto.Sign(digest, key)
			require.NoError(t, err)

			recovered, err := crypto.SigToPub(digest, sig)
			require.NoError(t, err)
			assert.Equal(t, v.SignerAddress, strings.ToLower(crypto.PubkeyToAddress(*recovered).Hex()),
				"recovered signer mismatch")

			// The vector signature carries the Ethereum-adjusted recovery id.
			sig[64] += 27
			assert.Equal(t, v.Signature, "0x"+common.Bytes2Hex(sig), "signature mismatch")
		})
	}
}

// recordingTypedDataSigner stands in for a custody provider that signs the
// typed data itself; it records what it was handed.
type recordingTypedDataSigner struct {
	got *signer.TypedData
}

func (r *recordingTypedDataSigner) Sign(context.Context, []byte) ([]byte, error) {
	return nil, errors.New("digest signing must not be used for a TypedDataSigner")
}

func (r *recordingTypedDataSigner) SignTypedData(_ context.Context, td *signer.TypedData) ([]byte, error) {
	r.got = td
	return []byte{0x01}, nil
}

func TestSignAdminAuthorization_TypedDataSigner(t *testing.T) {
	const sepoliaSelector = "16015286601757825753"
	wallet := common.HexToAddress("0x9f644089295bfa1402231508116aaac15c3d7c87")
	auth := &AdminAuthorization{
		EIP712Type: "Probe(address target,bytes data,bytes4 selector,uint256 opId,uint256 deadline)",
		Arguments: map[string]any{
			"target":   "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0",
			"data":     "0xdeadbeef",
			"selector": "0x12345678",
		},
		OpID:     big.NewInt(7),
		Deadline: big.NewInt(1_900_000_000),
	}
	h, err := NewHandler(nil)
	require.NoError(t, err)

	rec := &recordingTypedDataSigner{}
	hash, sig, err := h.SignAdminAuthorization(context.Background(), auth, rec, wallet, sepoliaSelector)
	require.NoError(t, err)
	assert.Equal(t, []byte{0x01}, sig)

	// The returned hash is the digest of the same typed data the custodian saw.
	wantHash, err := h.HashAdminAuthorization(auth, wallet, sepoliaSelector)
	require.NoError(t, err)
	assert.Equal(t, wantHash, hash)

	td := rec.got
	require.NotNil(t, td)
	assert.Equal(t, "Probe", td.PrimaryType)
	assert.Equal(t, int64(11155111), td.Domain.ChainID)
	assert.Equal(t, wallet.Hex(), td.Domain.VerifyingContract)
	assert.Equal(t, "CLLSmartAccount", td.Domain.Name)
	assert.Len(t, td.Types["EIP712Domain"], 4)
	assert.Len(t, td.Types["Probe"], 5)

	// The custodian view is JSON: dynamic and fixed bytes render as 0x hex.
	assert.Equal(t, "0xdeadbeef", td.Message["data"])
	assert.Equal(t, "0x12345678", td.Message["selector"])
	assert.Equal(t, "7", td.Message["opId"])
	assert.Equal(t, "1900000000", td.Message["deadline"])
}

func TestHashAdminAuthorization_ArgumentErrors(t *testing.T) {
	const sepoliaSelector = "16015286601757825753"
	wallet := common.HexToAddress("0x9f644089295bfa1402231508116aaac15c3d7c87")
	h, err := NewHandler(nil)
	require.NoError(t, err)

	newAuth := func(args map[string]any) *AdminAuthorization {
		return &AdminAuthorization{
			EIP712Type: UpgradeAuthorizationType,
			Arguments:  args,
			OpID:       big.NewInt(1),
			Deadline:   big.NewInt(1_900_000_000),
		}
	}

	_, err = h.HashAdminAuthorization(newAuth(map[string]any{}), wallet, sepoliaSelector)
	require.ErrorIs(t, err, ErrMissingArgument)

	for _, reserved := range []string{"opId", "deadline"} {
		_, err = h.HashAdminAuthorization(newAuth(map[string]any{
			"newImplementation": "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0",
			reserved:            "1",
		}), wallet, sepoliaSelector)
		require.ErrorIs(t, err, ErrReservedArgument, reserved)
	}
}
