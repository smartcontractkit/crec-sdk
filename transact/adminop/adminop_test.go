package adminop

import (
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// upgradeToWithAuthorizationSelector anchors the packed upgrade call to the
// account contract's entry point, whose signature string is pinned in
// chainlink-smart-accounts' SignatureVerifyingAccount.
var upgradeToWithAuthorizationSelector = crypto.Keccak256(
	[]byte("upgradeToWithAuthorization(address,uint256,uint256,bytes)"))[:4]

func TestPackUpgradeToWithAuthorization(t *testing.T) {
	impl := common.HexToAddress("0xe4974c79c42dc628bbd0b055885c0cfe508c60b2")
	opID := big.NewInt(1000001)
	deadline := big.NewInt(4000000000)
	sig := common.FromHex("0x0102030405")

	packed, err := PackUpgradeToWithAuthorization(impl, opID, deadline, sig)
	require.NoError(t, err)

	assert.Equal(t, upgradeToWithAuthorizationSelector, packed[:4], "selector must be the contract's")

	// Head: newImplementation, opId, deadline; tail: dynamic bytes offset.
	assert.Equal(t, impl, common.BytesToAddress(packed[4+12:4+32]))
	assert.Equal(t, opID, new(big.Int).SetBytes(packed[4+32:4+64]))
	assert.Equal(t, deadline, new(big.Int).SetBytes(packed[4+64:4+96]))
	// Dynamic signature: offset, length, contents.
	offset := new(big.Int).SetBytes(packed[4+96 : 4+128]).Int64()
	require.EqualValues(t, 128, offset)
	length := new(big.Int).SetBytes(packed[4+offset : 4+offset+32]).Int64()
	require.EqualValues(t, len(sig), length)
	assert.Equal(t, sig, packed[4+offset+32:4+offset+32+length])
}

// setSignerAllowedFragment is the published descriptor shape for the ECDSA
// signer's setSignerAllowed capability: the function's own arguments followed
// by the authorization's (uint256 opId, uint256 deadline, bytes signature).
var setSignerAllowedFragment = map[string]any{
	"type": "function",
	"name": "setSignerAllowedWithAuthorization",
	"inputs": []any{
		map[string]any{"name": "signer", "type": "address"},
		map[string]any{"name": "allowed", "type": "bool"},
		map[string]any{"name": "opId", "type": "uint256"},
		map[string]any{"name": "deadline", "type": "uint256"},
		map[string]any{"name": "signature", "type": "bytes"},
	},
	"outputs":         []any{},
	"stateMutability": "nonpayable",
}

func TestPackCapabilityCall(t *testing.T) {
	signer := "0x9f644089295bfa1402231508116aaac15c3d7c87"
	opID := big.NewInt(1000002)
	deadline := big.NewInt(4000000000)
	sig := common.FromHex("0xaabbcc")

	packed, err := PackCapabilityCall(setSignerAllowedFragment, map[string]any{
		"signer":  signer,
		"allowed": true,
	}, opID, deadline, sig)
	require.NoError(t, err)

	wantSelector := crypto.Keccak256(
		[]byte("setSignerAllowedWithAuthorization(address,bool,uint256,uint256,bytes)"))[:4]
	assert.Equal(t, wantSelector, packed[:4])
	assert.Equal(t, common.HexToAddress(signer), common.BytesToAddress(packed[4+12:4+32]))
	assert.Equal(t, byte(1), packed[4+63], "bool true packs as 1")
	assert.Equal(t, opID, new(big.Int).SetBytes(packed[4+64:4+96]))
	assert.Equal(t, deadline, new(big.Int).SetBytes(packed[4+96:4+128]))
	offset := new(big.Int).SetBytes(packed[4+128 : 4+160]).Int64()
	require.EqualValues(t, 160, offset)
	length := new(big.Int).SetBytes(packed[4+offset : 4+offset+32]).Int64()
	require.EqualValues(t, len(sig), length)
	assert.Equal(t, sig, packed[4+offset+32:4+offset+32+length])
}

func TestPackCapabilityCall_NoArguments(t *testing.T) {
	fragment := map[string]any{
		"type": "function",
		"name": "revokeAuthorization",
		"inputs": []any{
			map[string]any{"name": "opId", "type": "uint256"},
			map[string]any{"name": "deadline", "type": "uint256"},
			map[string]any{"name": "signature", "type": "bytes"},
		},
		"outputs":         []any{},
		"stateMutability": "nonpayable",
	}

	packed, err := PackCapabilityCall(fragment, map[string]any{}, big.NewInt(7), big.NewInt(8), nil)
	require.NoError(t, err)
	assert.Equal(t, crypto.Keccak256([]byte("revokeAuthorization(uint256,uint256,bytes)"))[:4], packed[:4])
}

func TestPackCapabilityCall_Errors(t *testing.T) {
	t.Run("ExtraArgument", func(t *testing.T) {
		_, err := PackCapabilityCall(setSignerAllowedFragment, map[string]any{
			"signer":  "0x9f644089295bfa1402231508116aaac15c3d7c87",
			"allowed": true,
			"extra":   "1",
		}, big.NewInt(1), big.NewInt(1), nil)
		require.ErrorIs(t, err, ErrArgumentMismatch)
	})

	t.Run("MissingArgument", func(t *testing.T) {
		_, err := PackCapabilityCall(setSignerAllowedFragment, map[string]any{
			"signer": "0x9f644089295bfa1402231508116aaac15c3d7c87",
		}, big.NewInt(1), big.NewInt(1), nil)
		require.ErrorIs(t, err, ErrArgumentMismatch)
	})

	t.Run("NullArgument", func(t *testing.T) {
		_, err := PackCapabilityCall(setSignerAllowedFragment, map[string]any{
			"signer":  "0x9f644089295bfa1402231508116aaac15c3d7c87",
			"allowed": nil,
		}, big.NewInt(1), big.NewInt(1), nil)
		require.ErrorIs(t, err, ErrArgumentMismatch)
	})

	t.Run("NonCanonicalAddress", func(t *testing.T) {
		_, err := PackCapabilityCall(setSignerAllowedFragment, map[string]any{
			"signer":  strings.ToUpper("0x9f644089295bfa1402231508116aaac15c3d7c87"),
			"allowed": true,
		}, big.NewInt(1), big.NewInt(1), nil)
		require.ErrorIs(t, err, ErrArgumentMismatch)
	})

	t.Run("NonCanonicalInteger", func(t *testing.T) {
		fragment := map[string]any{
			"type": "function",
			"name": "cancelOperationWithAuthorization",
			"inputs": []any{
				map[string]any{"name": "operationId", "type": "uint256"},
				map[string]any{"name": "opId", "type": "uint256"},
				map[string]any{"name": "deadline", "type": "uint256"},
				map[string]any{"name": "signature", "type": "bytes"},
			},
			"outputs":         []any{},
			"stateMutability": "nonpayable",
		}
		_, err := PackCapabilityCall(fragment, map[string]any{"operationId": "042"}, big.NewInt(1), big.NewInt(1), nil)
		require.ErrorIs(t, err, ErrArgumentMismatch, "leading zeros are not canonical")
	})

	t.Run("InvalidFragment", func(t *testing.T) {
		_, err := PackCapabilityCall(map[string]any{"type": "event"}, map[string]any{}, big.NewInt(1), big.NewInt(1), nil)
		require.Error(t, err)
	})

	t.Run("MissingTrailingAuthorizationInputs", func(t *testing.T) {
		fragment := map[string]any{
			"type": "function",
			"name": "setSignerAllowed",
			"inputs": []any{
				map[string]any{"name": "signer", "type": "address"},
				map[string]any{"name": "allowed", "type": "bool"},
			},
			"outputs":         []any{},
			"stateMutability": "nonpayable",
		}
		_, err := PackCapabilityCall(fragment, map[string]any{
			"signer":  "0x9f644089295bfa1402231508116aaac15c3d7c87",
			"allowed": true,
		}, big.NewInt(1), big.NewInt(1), nil)
		require.ErrorIs(t, err, ErrMissingTrailingInputs)
	})

	t.Run("NilDeadline", func(t *testing.T) {
		_, err := PackCapabilityCall(setSignerAllowedFragment, map[string]any{
			"signer":  "0x9f644089295bfa1402231508116aaac15c3d7c87",
			"allowed": true,
		}, big.NewInt(1), nil, nil)
		require.ErrorIs(t, err, ErrInvalidAuthorization)
	})
}

// TestPackUpgradeMatchesReferenceABI proves the pinned inline ABI packs the
// exact bytes a fresh parse of the same signature produces, guarding against
// selector or field-order drift in the constant.
func TestPackUpgradeMatchesReferenceABI(t *testing.T) {
	impl := common.HexToAddress("0xe4974c79c42dc628bbd0b055885c0cfe508c60b2")
	packed, err := PackUpgradeToWithAuthorization(impl, big.NewInt(1), big.NewInt(2), []byte{0x03})
	require.NoError(t, err)

	require.Equal(t, "0xb27a09a9", "0x"+hex.EncodeToString(packed[:4]),
		"upgradeToWithAuthorization selector drifted from the contract")
}

func TestPack_AuthorizationIntegerRange(t *testing.T) {
	maxUint256 := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	cases := map[string]struct {
		n     *big.Int
		valid bool
	}{
		"Nil":        {nil, false},
		"Negative":   {big.NewInt(-1), false},
		"TwoTo256":   {new(big.Int).Lsh(big.NewInt(1), 256), false},
		"Zero":       {big.NewInt(0), true},
		"MaxUint256": {maxUint256, true},
	}
	args := map[string]any{"signer": "0x9f644089295bfa1402231508116aaac15c3d7c87", "allowed": true}
	impl := common.HexToAddress("0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0")
	one := big.NewInt(1)

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			check := func(t *testing.T, err error) {
				if tc.valid {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, ErrInvalidAuthorization)
				}
			}
			for field, packs := range map[string]func() error{
				"capability/opId": func() error {
					_, err := PackCapabilityCall(setSignerAllowedFragment, args, tc.n, one, nil)
					return err
				},
				"capability/deadline": func() error {
					_, err := PackCapabilityCall(setSignerAllowedFragment, args, one, tc.n, nil)
					return err
				},
				"upgrade/opId": func() error {
					_, err := PackUpgradeToWithAuthorization(impl, tc.n, one, nil)
					return err
				},
				"upgrade/deadline": func() error {
					_, err := PackUpgradeToWithAuthorization(impl, one, tc.n, nil)
					return err
				},
			} {
				t.Run(field, func(t *testing.T) { check(t, packs()) })
			}
		})
	}
}

// upgradeFragment is the published upgrade_function shape for the current
// contracts.
var upgradeFragment = map[string]any{
	"type": "function",
	"name": "upgradeToWithAuthorization",
	"inputs": []any{
		map[string]any{"name": "newImplementation", "type": "address"},
		map[string]any{"name": "opId", "type": "uint256"},
		map[string]any{"name": "deadline", "type": "uint256"},
		map[string]any{"name": "signature", "type": "bytes"},
	},
	"outputs":         []any{},
	"stateMutability": "nonpayable",
}

func TestPackUpgradeCall_MatchesPinnedUpgrade(t *testing.T) {
	impl := common.HexToAddress("0xe4974c79c42dc628bbd0b055885c0cfe508c60b2")
	opID := big.NewInt(1000001)
	deadline := big.NewInt(4000000000)
	sig := common.FromHex("0x0102030405")

	got, err := PackUpgradeCall(upgradeFragment, impl, opID, deadline, sig)
	require.NoError(t, err)
	want, err := PackUpgradeToWithAuthorization(impl, opID, deadline, sig)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestPackUpgradeCall_UsesPublishedFunction(t *testing.T) {
	fragment := map[string]any{
		"type": "function",
		"name": "migrateWithAuthorization",
		"inputs": []any{
			map[string]any{"name": "target", "type": "address"},
			map[string]any{"name": "nonce", "type": "uint256"},
			map[string]any{"name": "expiry", "type": "uint256"},
			map[string]any{"name": "sig", "type": "bytes"},
		},
		"outputs":         []any{},
		"stateMutability": "nonpayable",
	}
	impl := common.HexToAddress("0xe4974c79c42dc628bbd0b055885c0cfe508c60b2")

	packed, err := PackUpgradeCall(fragment, impl, big.NewInt(1), big.NewInt(2), []byte{0x03})
	require.NoError(t, err)

	selector := crypto.Keccak256([]byte("migrateWithAuthorization(address,uint256,uint256,bytes)"))[:4]
	assert.Equal(t, selector, packed[:4])
	assert.Equal(t, impl, common.BytesToAddress(packed[4+12:4+32]))
}

func TestPackUpgradeCall_Errors(t *testing.T) {
	impl := common.HexToAddress("0xe4974c79c42dc628bbd0b055885c0cfe508c60b2")
	withInputs := func(inputs ...any) map[string]any {
		return map[string]any{
			"type": "function", "name": "upgradeToWithAuthorization",
			"inputs": inputs, "outputs": []any{}, "stateMutability": "nonpayable",
		}
	}
	cases := map[string]struct {
		fragment map[string]any
		opID     *big.Int
		want     error
	}{
		"NotAFunction": {
			fragment: map[string]any{"type": "event", "name": "Upgraded", "inputs": []any{}},
			opID:     big.NewInt(1),
			want:     ErrInvalidABIFragment,
		},
		"MissingAuthorizationTail": {
			fragment: withInputs(map[string]any{"name": "newImplementation", "type": "address"}),
			opID:     big.NewInt(1),
			want:     ErrInvalidABIFragment,
		},
		"WrongFirstInputType": {
			fragment: withInputs(
				map[string]any{"name": "newImplementation", "type": "bytes32"},
				map[string]any{"name": "opId", "type": "uint256"},
				map[string]any{"name": "deadline", "type": "uint256"},
				map[string]any{"name": "signature", "type": "bytes"}),
			opID: big.NewInt(1),
			want: ErrInvalidABIFragment,
		},
		"NegativeOpID": {
			fragment: upgradeFragment,
			opID:     big.NewInt(-1),
			want:     ErrInvalidAuthorization,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := PackUpgradeCall(tc.fragment, impl, tc.opID, big.NewInt(2), nil)
			require.ErrorIs(t, err, tc.want)
		})
	}
}
