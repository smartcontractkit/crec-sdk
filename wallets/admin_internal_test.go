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

	"github.com/smartcontractkit/crec-sdk/transact/signer"
)

var (
	errTestFailed  = errors.New("test: failed")
	errTestExpired = errors.New("test: expired")
)

type fakeSubmission struct {
	outcome apiClient.WalletUpgradeOutcome
	reason  *string
}

func fakeOutcome(s *fakeSubmission) (apiClient.WalletUpgradeOutcome, *string) {
	return s.outcome, s.reason
}

// awaitFake runs awaitOutcome against a getter that returns the given
// outcomes in order, repeating the last one.
func awaitFake(ctx context.Context, timeout time.Duration, outcomes ...apiClient.WalletUpgradeOutcome) (*fakeSubmission, int, error) {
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
	pending := apiClient.WalletUpgradeOutcomePending

	t.Run("SucceededAfterPending", func(t *testing.T) {
		res, calls, err := awaitFake(context.Background(), time.Second, pending, pending, apiClient.WalletUpgradeOutcomeSucceeded)
		require.NoError(t, err)
		assert.Equal(t, apiClient.WalletUpgradeOutcomeSucceeded, res.outcome)
		assert.Equal(t, 3, calls)
	})

	t.Run("FailedCarriesReasonAndResult", func(t *testing.T) {
		res, _, err := awaitFake(context.Background(), time.Second, apiClient.WalletUpgradeOutcomeFailed)
		require.ErrorIs(t, err, errTestFailed)
		assert.Contains(t, err.Error(), "execution reverted: Unauthorized()")
		require.NotNil(t, res)
		assert.Equal(t, apiClient.WalletUpgradeOutcomeFailed, res.outcome)
	})

	t.Run("ExpiredReturnsResult", func(t *testing.T) {
		res, _, err := awaitFake(context.Background(), time.Second, apiClient.WalletUpgradeOutcomeExpired)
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
		// TODO(human): assert what a caller-cancelled context must (and must
		// not) look like to errors.Is.
		_ = err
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
