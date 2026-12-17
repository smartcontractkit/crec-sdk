package wallets

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiClient "github.com/smartcontractkit/crec-api-go/client"

	"github.com/smartcontractkit/crec-sdk/apierror"
)

func TestClient_CreateUpgrade(t *testing.T) {
	t.Run("SuccessPendingThenAwaited", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)

		input := env.buildUpgradeInput(t, wallet, "2025.09.0", "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", 102, 101)
		accepted, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
		require.NoError(t, err)
		require.NotNil(t, accepted)
		assert.Equal(t, wallet.WalletId, accepted.WalletId)
		assert.Equal(t, apiClient.WalletActionOutcomePending, accepted.Outcome)
		assert.Equal(t, "2025.09.0", accepted.ToVersion)
		assert.NotEqual(t, uuid.Nil, accepted.UpgradeId)

		upgrading, err := env.client.Get(context.Background(), wallet.WalletId)
		require.NoError(t, err)
		assert.Equal(t, apiClient.WalletStatusUpgrading, upgrading.Status)

		pending, err := env.client.GetUpgrade(context.Background(), wallet.WalletId, accepted.UpgradeId)
		require.NoError(t, err)
		assert.Equal(t, "2025.09.0", pending.ToVersion)
		require.NotNil(t, pending.FromVersion)
		assert.Equal(t, "2025.06.0", *pending.FromVersion)
		assert.Equal(t, apiClient.WalletVersionChangeSourceCRECUpgrade, pending.Source)

		settled, err := env.client.AwaitUpgrade(context.Background(), wallet.WalletId, accepted.UpgradeId,
			10*time.Millisecond, 5*time.Second)
		require.NoError(t, err)
		assert.Equal(t, apiClient.WalletActionOutcomeSucceeded, settled.Outcome)

		// The wallet is recorded on the target version.
		after, err := env.client.Get(context.Background(), wallet.WalletId)
		require.NoError(t, err)
		require.NotNil(t, after.ImplementationVersion)
		assert.Equal(t, "2025.09.0", *after.ImplementationVersion)
	})

	t.Run("NilWalletID", func(t *testing.T) {
		env := setupMockEnv(t)
		_, err := env.client.CreateUpgrade(context.Background(), uuid.Nil, CreateUpgradeInput{})
		require.ErrorIs(t, err, ErrWalletIDRequired)
	})

	t.Run("EmptyTargetVersion", func(t *testing.T) {
		env := setupMockEnv(t)
		_, err := env.client.CreateUpgrade(context.Background(), uuid.New(), CreateUpgradeInput{})
		require.ErrorIs(t, err, ErrTargetVersionRequired)
	})

	t.Run("WalletNotFound", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		input := env.buildUpgradeInput(t, wallet, "2025.09.0", "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", 202, 201)

		_, err := env.client.CreateUpgrade(context.Background(), uuid.New(), input)
		require.Error(t, err)
		assert.ErrorIs(t, err, apierror.ErrWalletNotFound)
	})

	t.Run("TargetVersionNotFound", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		input := env.buildUpgradeInput(t, wallet, "1999.01.0", "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", 204, 203)

		_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
		require.Error(t, err)
		assert.ErrorIs(t, err, apierror.ErrWalletTypeVersionNotFound)
	})

	t.Run("TargetAlreadyRecorded", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		input := env.buildUpgradeInput(t, wallet, "2025.06.0", "0x5fbdb2315678afecb367f032d93f642f64180aa3", 206, 205)

		_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
		require.Error(t, err)
		assert.ErrorIs(t, err, apierror.ErrWalletUpgradeTargetAlreadyRecorded)
	})

	t.Run("UpgradeInProgress", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)

		first := env.buildUpgradeInput(t, wallet, "2025.09.0", "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", 208, 207)
		_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, first)
		require.NoError(t, err)

		second := env.buildUpgradeInput(t, wallet, "2025.09.0", "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", 210, 209)
		_, err = env.client.CreateUpgrade(context.Background(), wallet.WalletId, second)
		require.Error(t, err)
		assert.ErrorIs(t, err, apierror.ErrWalletUpgradeInProgress)
	})

	t.Run("AdminOperationInProgress", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		upgradeToLatest(t, env, wallet)

		descriptor := setSignerAllowedDescriptor(t, env.client)
		arguments := map[string]any{
			"signer":  "0x9f644089295bfa1402231508116aaac15c3d7c87",
			"allowed": true,
		}
		adminInput := env.buildAdminOperationInput(t, wallet, descriptor, "setSignerAllowed", arguments, 302, 301)
		_, err := env.client.CreateAdminOperation(context.Background(), wallet.WalletId, adminInput)
		require.NoError(t, err)

		upgrade := env.buildUpgradeInput(t, wallet, "2025.09.0", "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", 304, 303)
		_, err = env.client.CreateUpgrade(context.Background(), wallet.WalletId, upgrade)
		require.Error(t, err)
		assert.ErrorIs(t, err, apierror.ErrWalletAdminOperationInProgress)
	})

	t.Run("PayloadMismatch", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		input := env.buildUpgradeInput(t, wallet, "2025.09.0", "0x0000000000000000000000000000000000000bad", 212, 211)

		_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
		require.Error(t, err)
		assert.ErrorIs(t, err, apierror.ErrWalletUpgradePayloadMismatch)
	})

	t.Run("ClientSideRelayConstraints", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		base := env.buildUpgradeInput(t, wallet, "2025.09.0", "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", 214, 213)

		t.Run("CollidingOperationIDs", func(t *testing.T) {
			input := base
			input.Authorization.WalletOperationId = base.Operation.WalletOperationId
			_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
			require.ErrorIs(t, err, ErrOperationIDCollision)
		})

		t.Run("DeadlineMismatch", func(t *testing.T) {
			input := base
			input.Operation.Deadline = base.Authorization.Deadline + 1
			_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
			require.ErrorIs(t, err, ErrOperationDeadlineMismatch)
		})

		t.Run("ZeroAuthorizationDeadline", func(t *testing.T) {
			input := base
			input.Authorization.Deadline = 0
			_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
			require.ErrorIs(t, err, ErrAuthorizationDeadline)
		})

		t.Run("NoTransactions", func(t *testing.T) {
			input := base
			input.Operation.Transactions = nil
			_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
			require.ErrorIs(t, err, ErrSingleTransactionRequired)
		})

		t.Run("TooManyTransactions", func(t *testing.T) {
			input := base
			input.Operation.Transactions = append(slices.Clone(base.Operation.Transactions), base.Operation.Transactions[0])
			_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
			require.ErrorIs(t, err, ErrSingleTransactionRequired)
		})
	})
}

func TestClient_ListUpgrades(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		input := env.buildUpgradeInput(t, wallet, "2025.09.0", "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", 302, 301)
		_, err := env.client.CreateUpgrade(context.Background(), wallet.WalletId, input)
		require.NoError(t, err)

		upgrades, hasMore, err := env.client.ListUpgrades(context.Background(), wallet.WalletId, ListUpgradesInput{})
		require.NoError(t, err)
		assert.False(t, hasMore)
		require.Len(t, upgrades, 1)
		assert.Equal(t, "2025.09.0", upgrades[0].ToVersion)

		source := apiClient.WalletVersionChangeSourceCRECUpgrade
		filtered, _, err := env.client.ListUpgrades(context.Background(), wallet.WalletId, ListUpgradesInput{Source: &source})
		require.NoError(t, err)
		assert.Len(t, filtered, 1)

		correction := apiClient.WalletVersionChangeSourceOperatorCorrection
		filtered, _, err = env.client.ListUpgrades(context.Background(), wallet.WalletId, ListUpgradesInput{Source: &correction})
		require.NoError(t, err)
		assert.Empty(t, filtered)
	})

	t.Run("WalletNotFound", func(t *testing.T) {
		env := setupMockEnv(t)
		_, _, err := env.client.ListUpgrades(context.Background(), uuid.New(), ListUpgradesInput{})
		require.Error(t, err)
		assert.ErrorIs(t, err, apierror.ErrWalletNotFound)
	})

	t.Run("InvalidLimit", func(t *testing.T) {
		env := setupMockEnv(t)
		zero := 0
		_, _, err := env.client.ListUpgrades(context.Background(), uuid.New(), ListUpgradesInput{Limit: &zero})
		require.ErrorIs(t, err, ErrInvalidLimit)
	})
}

func TestClient_GetUpgrade(t *testing.T) {
	t.Run("NotFound", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)

		_, err := env.client.GetUpgrade(context.Background(), wallet.WalletId, uuid.New())
		require.Error(t, err)
		assert.ErrorIs(t, err, apierror.ErrWalletUpgradeNotFound)
	})

	t.Run("NilUpgradeID", func(t *testing.T) {
		env := setupMockEnv(t)
		_, err := env.client.GetUpgrade(context.Background(), uuid.New(), uuid.Nil)
		require.ErrorIs(t, err, ErrUpgradeIDRequired)
	})
}

func TestClient_ResolveUpgradeTarget_And_UpgradeWallet(t *testing.T) {
	t.Run("EndToEnd", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		ctx := context.Background()

		// Discover and inspect: label beside the resolved address.
		target, err := env.client.ResolveUpgradeTarget(ctx, wallet.WalletId, "2025.09.0")
		require.NoError(t, err)
		assert.Equal(t, "2025.09.0", target.Version)
		assert.Equal(t, "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0", target.ImplementationAddress)
		assert.Equal(t, "2025.06.0", target.CurrentVersion)
		assert.False(t, target.IsDefaultOnNetwork)

		// Sign, submit, and poll to a terminal outcome.
		upgrade, err := env.client.UpgradeWallet(ctx, wallet.WalletId, target, AdminOptions{
			OwnerSigner:  env.signer,
			Deadline:     time.Now().Add(time.Hour),
			PollInterval: 10 * time.Millisecond,
			PollTimeout:  5 * time.Second,
		})
		require.NoError(t, err)
		require.NotNil(t, upgrade)
		assert.Equal(t, apiClient.WalletActionOutcomeSucceeded, upgrade.Outcome)

		after, err := env.client.Get(ctx, wallet.WalletId)
		require.NoError(t, err)
		require.NotNil(t, after.ImplementationVersion)
		assert.Equal(t, "2025.09.0", *after.ImplementationVersion)
	})

	t.Run("NoDeploymentOnNetwork", func(t *testing.T) {
		env := setupMockEnv(t)
		// A wallet on a chain the mock catalog deploys nothing to.
		other, err := env.client.Create(context.Background(), CreateInput{
			Name:               "no-deploy-" + uuid8(),
			ChainSelector:      "1338",
			WalletOwnerAddress: env.address.Hex(),
			WalletType:         apiClient.WalletTypeECDSA,
			Configuration:      apiClient.WalletConfiguration{},
		})
		require.NoError(t, err)

		_, err = env.client.ResolveUpgradeTarget(context.Background(), other.WalletId, "2025.09.0")
		require.ErrorIs(t, err, ErrNoDeploymentOnNetwork)
		require.ErrorIs(t, err, apierror.ErrWalletTypeVersionNotDeployed)
	})

	t.Run("TargetVersionNotFound", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		_, err := env.client.ResolveUpgradeTarget(context.Background(), wallet.WalletId, "1999.01.0")
		require.ErrorIs(t, err, apierror.ErrWalletTypeVersionNotFound)
	})

	t.Run("UpgradeWalletValidation", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		target, err := env.client.ResolveUpgradeTarget(context.Background(), wallet.WalletId, "2025.09.0")
		require.NoError(t, err)

		_, err = env.client.UpgradeWallet(context.Background(), wallet.WalletId, nil, AdminOptions{
			OwnerSigner: env.signer,
			Deadline:    time.Now().Add(time.Hour),
		})
		require.ErrorIs(t, err, ErrUpgradeTargetRequired)

		_, err = env.client.UpgradeWallet(context.Background(), wallet.WalletId, target, AdminOptions{
			Deadline: time.Now().Add(time.Hour),
		})
		require.ErrorIs(t, err, ErrOwnerSignerRequired)

		_, err = env.client.UpgradeWallet(context.Background(), wallet.WalletId, target, AdminOptions{
			OwnerSigner: env.signer,
		})
		require.ErrorIs(t, err, ErrDeadlineRequired)
	})

	t.Run("NoVersionRecorded", func(t *testing.T) {
		env := setupMockEnv(t)
		// The mock records no default version on a chain it deploys nothing to.
		other, err := env.client.Create(context.Background(), CreateInput{
			Name:               "no-version-" + uuid8(),
			ChainSelector:      "1338",
			WalletOwnerAddress: env.address.Hex(),
			WalletType:         apiClient.WalletTypeECDSA,
			Configuration:      apiClient.WalletConfiguration{},
		})
		require.NoError(t, err)

		_, err = env.client.UpgradeWallet(context.Background(), other.WalletId, &UpgradeTarget{
			WalletType:            apiClient.WalletTypeECDSA,
			Version:               "2025.09.0",
			ImplementationAddress: "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0",
		}, AdminOptions{OwnerSigner: env.signer, Deadline: time.Now().Add(time.Hour)})
		require.ErrorIs(t, err, ErrNoVersionRecorded)
	})
}

func TestClient_UpgradeWallet_Behaviour(t *testing.T) {
	t.Run("TimeoutReturnsSubmittedUpgradeAndResumes", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		ctx := context.Background()
		target, err := env.client.ResolveUpgradeTarget(ctx, wallet.WalletId, "2025.09.0")
		require.NoError(t, err)

		// The mock settles 50ms after submission, well past this timeout.
		upgrade, err := env.client.UpgradeWallet(ctx, wallet.WalletId, target, AdminOptions{
			OwnerSigner:  env.signer,
			Deadline:     time.Now().Add(time.Hour),
			PollInterval: time.Millisecond,
			PollTimeout:  time.Millisecond,
		})
		require.ErrorIs(t, err, ErrAwaitTimeout)
		assert.Nil(t, upgrade)
		var notSettled *UpgradeNotSettledError
		require.ErrorAs(t, err, &notSettled)
		require.NotNil(t, notSettled.Accepted)
		require.NotEqual(t, uuid.Nil, notSettled.Accepted.UpgradeId)
		assert.Equal(t, apiClient.WalletActionOutcomePending, notSettled.Accepted.Outcome)

		settled, err := env.client.AwaitUpgrade(ctx, wallet.WalletId, notSettled.Accepted.UpgradeId, 10*time.Millisecond, 5*time.Second)
		require.NoError(t, err)
		assert.Equal(t, apiClient.WalletActionOutcomeSucceeded, settled.Outcome)
	})

	t.Run("RejectsBeforeSigning", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		target, err := env.client.ResolveUpgradeTarget(context.Background(), wallet.WalletId, "2025.09.0")
		require.NoError(t, err)

		cases := map[string]struct {
			mutate func(UpgradeTarget) *UpgradeTarget
			want   error
		}{
			"EmptyVersion": {
				func(tg UpgradeTarget) *UpgradeTarget { tg.Version = ""; return &tg }, ErrTargetVersionRequired},
			"InvalidImplementationAddress": {
				func(tg UpgradeTarget) *UpgradeTarget { tg.ImplementationAddress = "0xnot-an-address"; return &tg }, ErrInvalidImplementationAddress},
			"TargetTypeMismatch": {
				func(tg UpgradeTarget) *UpgradeTarget { tg.WalletType = "rsa"; return &tg }, ErrTargetTypeMismatch},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				owner := &countingSigner{inner: env.signer}
				_, err := env.client.UpgradeWallet(context.Background(), wallet.WalletId, tc.mutate(*target), AdminOptions{
					OwnerSigner: owner,
					Deadline:    time.Now().Add(time.Hour),
				})
				require.ErrorIs(t, err, tc.want)
				if errors.Is(tc.want, ErrTargetTypeMismatch) {
					require.ErrorIs(t, err, apierror.ErrWalletUpgradeTypeMismatch)
				}
				assert.Zero(t, owner.calls.Load(), "owner must not sign a submission that is rejected")
			})
		}
	})

	t.Run("OperationSignerOverride", func(t *testing.T) {
		env := setupMockEnv(t)
		wallet := env.createWallet(t)
		ctx := context.Background()
		target, err := env.client.ResolveUpgradeTarget(ctx, wallet.WalletId, "2025.09.0")
		require.NoError(t, err)

		owner := &countingSigner{inner: env.signer}
		operator := &countingSigner{inner: env.signer}
		_, err = env.client.UpgradeWallet(ctx, wallet.WalletId, target, AdminOptions{
			OwnerSigner:     owner,
			OperationSigner: operator,
			Deadline:        time.Now().Add(time.Hour),
			PollInterval:    10 * time.Millisecond,
			PollTimeout:     5 * time.Second,
		})
		require.NoError(t, err)
		assert.Equal(t, int32(1), owner.calls.Load(), "owner signs only the authorization")
		assert.Equal(t, int32(1), operator.calls.Load(), "operation signer signs only the relaying operation")
	})
}
