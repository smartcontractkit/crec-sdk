package wallets

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiClient "github.com/smartcontractkit/crec-api-go/client"

	"github.com/smartcontractkit/crec-sdk/transact/eip712"
	"github.com/smartcontractkit/crec-sdk/transact/signer"
)

func TestUpgradeAuthorizationArguments(t *testing.T) {
	const impl = "0x9FE46736679d2D9a65F0992F2272dE9f3c7fa6e0"

	t.Run("KeysAddressUnderPublishedFieldName", func(t *testing.T) {
		args, err := upgradeAuthorizationArguments(
			"MigrateAuthorization(address target,uint256 opId,uint256 deadline)", impl)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"target": "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0"}, args)
	})

	t.Run("PinnedUpgradeType", func(t *testing.T) {
		args, err := upgradeAuthorizationArguments(eip712.UpgradeAuthorizationType, impl)
		require.NoError(t, err)
		assert.Contains(t, args, "newImplementation")
	})

	for name, typeString := range map[string]string{
		"Unparseable":         "not a type",
		"NoArgument":          "UpgradeAuthorization(uint256 opId,uint256 deadline)",
		"NonAddressArgument":  "UpgradeAuthorization(bytes32 newImplementation,uint256 opId,uint256 deadline)",
		"TwoAddressArguments": "UpgradeAuthorization(address a,address b,uint256 opId,uint256 deadline)",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := upgradeAuthorizationArguments(typeString, impl)
			require.ErrorIs(t, err, eip712.ErrInvalidEIP712Type)
		})
	}
}

var (
	errTestFailed  = errors.New("test: failed")
	errTestExpired = errors.New("test: expired")
)

type fakeSubmission struct {
	outcome apiClient.WalletActionOutcome
	reason  *string
}

func fakeOutcome(s *fakeSubmission) (apiClient.WalletActionOutcome, *string) {
	return s.outcome, s.reason
}

// awaitFake runs awaitOutcome against a getter that returns the given
// outcomes in order, repeating the last one.
func awaitFake(ctx context.Context, timeout time.Duration, outcomes ...apiClient.WalletActionOutcome) (*fakeSubmission, int, error) {
	calls := 0
	reason := "execution reverted: Unauthorized()"
	res, err := awaitOutcome(ctx, time.Millisecond, timeout,
		func(context.Context) (*fakeSubmission, error) {
			o := outcomes[min(calls, len(outcomes)-1)]
			calls++
			return &fakeSubmission{outcome: o, reason: &reason}, nil
		},
		fakeOutcome, errTestFailed, errTestExpired)
	return res, calls, err
}

func TestAwaitOutcome(t *testing.T) {
	pending := apiClient.WalletActionOutcomePending

	t.Run("SucceededAfterPending", func(t *testing.T) {
		res, calls, err := awaitFake(context.Background(), time.Second, pending, pending, apiClient.WalletActionOutcomeSucceeded)
		require.NoError(t, err)
		assert.Equal(t, apiClient.WalletActionOutcomeSucceeded, res.outcome)
		assert.Equal(t, 3, calls)
	})

	t.Run("FailedCarriesReasonAndResult", func(t *testing.T) {
		res, _, err := awaitFake(context.Background(), time.Second, apiClient.WalletActionOutcomeFailed)
		require.ErrorIs(t, err, errTestFailed)
		assert.Contains(t, err.Error(), "execution reverted: Unauthorized()")
		require.NotNil(t, res)
		assert.Equal(t, apiClient.WalletActionOutcomeFailed, res.outcome)
	})

	t.Run("ExpiredReturnsResult", func(t *testing.T) {
		res, _, err := awaitFake(context.Background(), time.Second, apiClient.WalletActionOutcomeExpired)
		require.ErrorIs(t, err, errTestExpired)
		require.NotNil(t, res)
	})

	t.Run("TimeoutBetweenPolls", func(t *testing.T) {
		res, _, err := awaitFake(context.Background(), 20*time.Millisecond, pending)
		require.ErrorIs(t, err, ErrAwaitTimeout)
		assert.Nil(t, res)
	})

	t.Run("TimeoutDuringRequest", func(t *testing.T) {
		_, err := awaitOutcome(context.Background(), time.Millisecond, 20*time.Millisecond,
			func(ctx context.Context) (*fakeSubmission, error) {
				<-ctx.Done()
				return nil, errors.Join(ErrGetUpgrade, ctx.Err())
			},
			fakeOutcome, errTestFailed, errTestExpired)
		require.ErrorIs(t, err, ErrAwaitTimeout)
		require.ErrorIs(t, err, ErrGetUpgrade)
	})

	t.Run("ParentCancelIsNotTimeout", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := awaitOutcome(ctx, time.Millisecond, time.Second,
			func(ctx context.Context) (*fakeSubmission, error) {
				return nil, ctx.Err()
			},
			fakeOutcome, errTestFailed, errTestExpired)
		require.ErrorIs(t, err, context.Canceled)
		assert.NotErrorIs(t, err, ErrAwaitTimeout)
	})

	t.Run("NonTimeoutErrorUnwrapped", func(t *testing.T) {
		boom := errors.New("boom")
		_, err := awaitOutcome(context.Background(), time.Millisecond, time.Second,
			func(context.Context) (*fakeSubmission, error) { return nil, boom },
			fakeOutcome, errTestFailed, errTestExpired)
		require.ErrorIs(t, err, boom)
		assert.NotErrorIs(t, err, ErrAwaitTimeout)
	})
}

// countingSigner records how many digests it signed, to prove a flow rejected
// its input before asking the owner for a signature.
type countingSigner struct {
	inner signer.Signer
	calls atomic.Int32
}

func (c *countingSigner) Sign(ctx context.Context, hash []byte) ([]byte, error) {
	c.calls.Add(1)
	return c.inner.Sign(ctx, hash)
}
