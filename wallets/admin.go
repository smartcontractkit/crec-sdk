package wallets

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/uuid"

	apiClient "github.com/smartcontractkit/crec-api-go/client"

	"github.com/smartcontractkit/crec-sdk/apierror"
	"github.com/smartcontractkit/crec-sdk/transact/adminop"
	"github.com/smartcontractkit/crec-sdk/transact/eip712"
	"github.com/smartcontractkit/crec-sdk/transact/signer"
	transactTypes "github.com/smartcontractkit/crec-sdk/transact/types"
)

// High-level administrative flow errors.
var (
	ErrOwnerSignerRequired   = errors.New("owner signer is required")
	ErrUpgradeTargetRequired = errors.New("upgrade target is required")
	ErrWalletAddressMissing  = errors.New("wallet has no address")
	ErrDeadlineRequired      = errors.New("deadline is required and must be in the future")
	ErrUpgradeFailed         = errors.New("wallet upgrade failed")
	ErrUpgradeExpired        = errors.New("wallet upgrade expired")
	ErrAdminOperationFailed  = errors.New("wallet admin operation failed")
	ErrAdminOperationExpired = errors.New("wallet admin operation expired")
	ErrNoVersionRecorded     = errors.New("wallet has no recorded implementation version")
	ErrAwaitTimeout          = errors.New("timed out waiting for a terminal outcome")

	// The client-side checks below catch, before signing, conditions the
	// courier would reject. Each wraps the matching apierror sentinel, so
	// errors.Is against the apierror value matches either origin.

	// ErrNoDeploymentOnNetwork is returned when the resolved version has no
	// deployment on the wallet's network.
	ErrNoDeploymentOnNetwork = fmt.Errorf("version not deployed on the wallet's network: %w",
		apierror.ErrWalletTypeVersionNotDeployed)
	// ErrCapabilityNotPublished is returned when the wallet's recorded version
	// does not publish the named capability in the catalog.
	ErrCapabilityNotPublished = fmt.Errorf("capability not published by the wallet's recorded version: %w",
		apierror.ErrWalletCapabilityNotSupported)
	// ErrTargetTypeMismatch is returned when the upgrade target belongs to a
	// different wallet type than the wallet.
	ErrTargetTypeMismatch = fmt.Errorf("upgrade target belongs to a different wallet type: %w",
		apierror.ErrWalletUpgradeTypeMismatch)
	// ErrVersionNotUpgradeable is returned when the wallet's recorded version
	// publishes no upgrade function in the catalog.
	ErrVersionNotUpgradeable = fmt.Errorf("wallet's recorded version publishes no upgrade function: %w",
		apierror.ErrWalletNotUpgradeable)
)

// UpgradeNotSettledError is returned by [Client.UpgradeWallet] when the
// upgrade was accepted but polling failed or timed out before a terminal
// outcome. Accepted is the API's accepted-upgrade response; follow it with
// [Client.AwaitUpgrade] using Accepted.UpgradeId. It unwraps to the polling
// error, so errors.Is(err, ErrAwaitTimeout) still matches.
type UpgradeNotSettledError struct {
	Accepted *apiClient.WalletUpgrade
	Err      error
}

func (e *UpgradeNotSettledError) Error() string {
	return fmt.Sprintf("upgrade %s accepted but not settled: %v", e.Accepted.UpgradeId, e.Err)
}

func (e *UpgradeNotSettledError) Unwrap() error { return e.Err }

// UpgradeTarget is the resolved, inspectable fact an upgrade commits to: the
// version label beside the implementation address the owner signs. Build it
// with [Client.ResolveUpgradeTarget], inspect it, then pass it to
// [Client.UpgradeWallet]; what the owner inspects is what they sign.
type UpgradeTarget struct {
	// WalletType is the wallet type the target version belongs to.
	WalletType apiClient.WalletType
	// Version is the target implementation version label.
	Version string
	// ImplementationAddress is the version's implementation address on the
	// wallet's network, the value the authorization commits to.
	ImplementationAddress string
	// CurrentVersion is the version the wallet is recorded on, empty where
	// none was recorded.
	CurrentVersion string
	// IsDefaultOnNetwork reports whether the target is the wallet type's
	// default on the wallet's network.
	IsDefaultOnNetwork bool
}

// ResolveUpgradeTarget resolves the catalog facts for upgrading a wallet to
// targetVersion: the implementation address on the wallet's network, whether
// it is the default there, and the version the wallet is recorded on. Render
// the version label and address for owner inspection before signing.
//
// Parameters:
//   - ctx: The context for the request.
//   - walletID: The UUID of the wallet.
//   - targetVersion: The published version label to resolve.
func (c *Client) ResolveUpgradeTarget(
	ctx context.Context,
	walletID uuid.UUID,
	targetVersion string,
) (*UpgradeTarget, error) {
	if walletID == uuid.Nil {
		return nil, ErrWalletIDRequired
	}
	if targetVersion == "" {
		return nil, ErrTargetVersionRequired
	}

	wallet, err := c.Get(ctx, walletID)
	if err != nil {
		return nil, err
	}

	version, err := c.GetTypeVersion(ctx, wallet.WalletType, targetVersion)
	if err != nil {
		return nil, err
	}

	target := &UpgradeTarget{
		WalletType: version.WalletType,
		Version:    version.ImplementationVersion,
	}
	if wallet.ImplementationVersion != nil {
		target.CurrentVersion = *wallet.ImplementationVersion
	}
	for _, d := range version.Deployments {
		if d.ChainSelector == wallet.ChainSelector {
			target.ImplementationAddress = d.ImplementationAddress
			target.IsDefaultOnNetwork = d.IsDefault
			break
		}
	}
	if target.ImplementationAddress == "" {
		return nil, fmt.Errorf("%w: version %s is not deployed on chain %s",
			ErrNoDeploymentOnNetwork, targetVersion, wallet.ChainSelector)
	}
	return target, nil
}

// AdminOptions configures [Client.UpgradeWallet] and
// [Client.SubmitAdminOperation].
//   - OwnerSigner: Signs the administrative authorization. Required; the
//     wallet's owner identity (ECDSA key).
//   - OperationSigner: Signs the relaying operation. Optional; defaults to
//     OwnerSigner. Required separately when the owner is not an allowed
//     operation signer of the wallet.
//   - Deadline: Expiry shared by the authorization and the operation. Required;
//     must be in the future. A stalled submission expires back to operational.
//   - AuthorizationOpID: The authorization's identifier in the wallet's
//     admin-authorization namespace. Optional; a random uint256 is generated.
//   - OperationOpID: The relaying operation's identifier in the
//     executed-operation namespace. Optional; a random uint256 is generated.
//     Must differ from AuthorizationOpID.
//   - PollInterval: How often the submission is polled. Optional; defaults
//     to 1s.
//   - PollTimeout: How long to wait for a terminal outcome. Optional; defaults
//     to 5 minutes.
type AdminOptions struct {
	OwnerSigner       signer.Signer
	OperationSigner   signer.Signer
	Deadline          time.Time
	AuthorizationOpID *big.Int
	OperationOpID     *big.Int
	PollInterval      time.Duration
	PollTimeout       time.Duration
}

// UpgradeWallet builds, signs, submits and awaits a wallet upgrade: it signs
// the upgrade authorization the wallet's recorded version publishes as its
// upgrade_function with the owner identity, relays it as a
// signed self-call operation on the wallet, submits it, and polls until the
// outcome is terminal. On a failed or expired outcome it returns the upgrade
// alongside [ErrUpgradeFailed] (with the verbatim revert reason) or
// [ErrUpgradeExpired]. If polling fails or times out after submission, it
// returns a nil upgrade and an [*UpgradeNotSettledError] carrying the accepted
// upgrade; resume with [Client.AwaitUpgrade].
//
// Parameters:
//   - ctx: The context for the request.
//   - walletID: The UUID of the wallet to upgrade.
//   - target: The resolved upgrade target, from [Client.ResolveUpgradeTarget].
//   - opts: Signing, deadline and polling options.
func (c *Client) UpgradeWallet(
	ctx context.Context,
	walletID uuid.UUID,
	target *UpgradeTarget,
	opts AdminOptions,
) (*apiClient.WalletUpgrade, error) {
	if walletID == uuid.Nil {
		return nil, ErrWalletIDRequired
	}
	if target == nil {
		return nil, ErrUpgradeTargetRequired
	}
	// Checked before signing: CreateUpgrade rejects these, and failing after
	// the owner signs would leave a live authorization behind an error.
	if target.Version == "" {
		return nil, ErrTargetVersionRequired
	}
	if !common.IsHexAddress(target.ImplementationAddress) {
		return nil, ErrInvalidImplementationAddress
	}
	if err := opts.validate(); err != nil {
		return nil, err
	}

	wallet, err := c.relayWallet(ctx, walletID)
	if err != nil {
		return nil, err
	}
	if target.WalletType != "" && target.WalletType != wallet.WalletType {
		return nil, fmt.Errorf("%w: target is for wallet type %s, wallet is %s",
			ErrTargetTypeMismatch, target.WalletType, wallet.WalletType)
	}

	// The wallet's recorded version publishes the function that upgrades a
	// wallet off it; the courier decodes the calldata against that function.
	if wallet.ImplementationVersion == nil || *wallet.ImplementationVersion == "" {
		return nil, ErrNoVersionRecorded
	}
	current, err := c.GetTypeVersion(ctx, wallet.WalletType, *wallet.ImplementationVersion)
	if err != nil {
		return nil, err
	}
	if current.UpgradeFunction == nil {
		return nil, fmt.Errorf("%w: version %s of %s",
			ErrVersionNotUpgradeable, *wallet.ImplementationVersion, wallet.WalletType)
	}
	upgradeFunction := *current.UpgradeFunction
	arguments, err := upgradeAuthorizationArguments(upgradeFunction.Eip712Type, target.ImplementationAddress)
	if err != nil {
		return nil, err
	}

	implementation := common.HexToAddress(target.ImplementationAddress)
	authorization, operation, err := c.signRelay(ctx, wallet, upgradeFunction.Eip712Type, arguments, opts,
		func(opID, deadline *big.Int, sig []byte) ([]byte, error) {
			return adminop.PackUpgradeCall(upgradeFunction.AbiFragment, implementation, opID, deadline, sig)
		})
	if err != nil {
		return nil, err
	}

	accepted, err := c.CreateUpgrade(ctx, walletID, CreateUpgradeInput{
		TargetVersion: target.Version,
		Authorization: authorization,
		Operation:     operation,
	})
	if err != nil {
		return nil, err
	}

	awaited, err := c.AwaitUpgrade(ctx, walletID, accepted.UpgradeId, opts.PollInterval, opts.PollTimeout)
	if awaited == nil {
		// The upgrade exists server-side; hand the caller what the API
		// returned so they can resume with AwaitUpgrade.
		return nil, &UpgradeNotSettledError{Accepted: accepted, Err: err}
	}
	return awaited, err
}

// AwaitUpgrade polls the upgrade until its outcome is terminal (succeeded,
// failed or expired) or the timeout elapses. On failed or expired it returns
// the upgrade alongside [ErrUpgradeFailed] (with the verbatim revert reason)
// or [ErrUpgradeExpired].
func (c *Client) AwaitUpgrade(
	ctx context.Context,
	walletID, upgradeID uuid.UUID,
	pollInterval, pollTimeout time.Duration,
) (*apiClient.WalletUpgrade, error) {
	return awaitOutcome(ctx, pollInterval, pollTimeout,
		func(ctx context.Context) (*apiClient.WalletUpgrade, error) {
			return c.GetUpgrade(ctx, walletID, upgradeID)
		},
		func(u *apiClient.WalletUpgrade) (apiClient.WalletActionOutcome, *string) {
			return u.Outcome, u.FailureReason
		},
		ErrUpgradeFailed, ErrUpgradeExpired)
}

// SubmitAdminOperation builds, signs, submits and awaits an administrative
// wallet operation for a capability the wallet's recorded version publishes:
// it resolves the capability from the catalog, signs its pinned EIP-712 struct
// with the owner identity, relays the packed call as a signed self-call
// operation, submits it, and polls until the outcome is terminal. If polling
// fails or times out after submission, it returns the submitted operation
// alongside the error; resume with [Client.AwaitAdminOperation]. Arguments
// must be canonically encoded exactly as submitted (integers as decimal
// strings, addresses and byte strings lowercase 0x hex, booleans and strings
// as JSON values).
//
// Parameters:
//   - ctx: The context for the request.
//   - walletID: The UUID of the wallet.
//   - capability: The capability name the wallet's recorded version publishes.
//   - arguments: Values keyed by parameter name, canonically encoded.
//   - opts: Signing, deadline and polling options.
func (c *Client) SubmitAdminOperation(
	ctx context.Context,
	walletID uuid.UUID,
	capability string,
	arguments map[string]any,
	opts AdminOptions,
) (*apiClient.WalletAdminOperation, error) {
	if walletID == uuid.Nil {
		return nil, ErrWalletIDRequired
	}
	if capability == "" {
		return nil, ErrCapabilityRequired
	}
	if arguments == nil {
		return nil, ErrArgumentsRequired
	}
	if err := opts.validate(); err != nil {
		return nil, err
	}

	wallet, err := c.relayWallet(ctx, walletID)
	if err != nil {
		return nil, err
	}
	if wallet.ImplementationVersion == nil || *wallet.ImplementationVersion == "" {
		return nil, ErrNoVersionRecorded
	}

	// The wallet's recorded version publishes the capabilities it accepts.
	version, err := c.GetTypeVersion(ctx, wallet.WalletType, *wallet.ImplementationVersion)
	if err != nil {
		return nil, err
	}
	var descriptor *apiClient.WalletCapabilityDescriptor
	for i := range version.Capabilities {
		if version.Capabilities[i].Name == capability {
			descriptor = &version.Capabilities[i]
			break
		}
	}
	if descriptor == nil {
		return nil, fmt.Errorf("%w: version %s of %s does not publish %q",
			ErrCapabilityNotPublished, *wallet.ImplementationVersion, wallet.WalletType, capability)
	}

	authorization, operation, err := c.signRelay(ctx, wallet, descriptor.Eip712Type, arguments, opts,
		func(opID, deadline *big.Int, sig []byte) ([]byte, error) {
			return adminop.PackCapabilityCall(descriptor.AbiFragment, arguments, opID, deadline, sig)
		})
	if err != nil {
		return nil, err
	}

	adminOp, err := c.CreateAdminOperation(ctx, walletID, CreateAdminOperationInput{
		Capability:    capability,
		Arguments:     arguments,
		Authorization: authorization,
		Operation:     operation,
	})
	if err != nil {
		return nil, err
	}

	awaited, err := c.AwaitAdminOperation(ctx, walletID, adminOp.AdminOperationId, opts.PollInterval, opts.PollTimeout)
	if awaited == nil {
		// The operation exists server-side; keep its ID with the caller so they
		// can resume with AwaitAdminOperation.
		return adminOp, err
	}
	return awaited, err
}

// AwaitAdminOperation polls the administrative operation until its outcome is
// terminal (succeeded, failed or expired) or the timeout elapses. On failed or
// expired it returns the operation alongside [ErrAdminOperationFailed] (with
// the verbatim revert reason) or [ErrAdminOperationExpired].
func (c *Client) AwaitAdminOperation(
	ctx context.Context,
	walletID, adminOperationID uuid.UUID,
	pollInterval, pollTimeout time.Duration,
) (*apiClient.WalletAdminOperation, error) {
	return awaitOutcome(ctx, pollInterval, pollTimeout,
		func(ctx context.Context) (*apiClient.WalletAdminOperation, error) {
			return c.GetAdminOperation(ctx, walletID, adminOperationID)
		},
		func(op *apiClient.WalletAdminOperation) (apiClient.WalletActionOutcome, *string) {
			return op.Outcome, op.FailureReason
		},
		ErrAdminOperationFailed, ErrAdminOperationExpired)
}

func (o AdminOptions) validate() error {
	if o.OwnerSigner == nil {
		return ErrOwnerSignerRequired
	}
	if o.Deadline.IsZero() || !o.Deadline.After(time.Now()) {
		return ErrDeadlineRequired
	}
	return nil
}

// upgradeAuthorizationArguments keys the implementation address under the one
// argument field of the published upgrade struct, whatever the version named
// it. The struct must carry exactly one address argument besides opId and
// deadline.
func upgradeAuthorizationArguments(eip712Type, implementationAddress string) (map[string]any, error) {
	_, fields, err := eip712.ParseEIP712Type(eip712Type)
	if err != nil {
		return nil, err
	}
	arguments := map[string]any{}
	for _, f := range fields {
		if f.Name == "opId" || f.Name == "deadline" {
			continue
		}
		if f.Type != "address" || len(arguments) > 0 {
			return nil, fmt.Errorf("%w: upgrade struct %q must carry exactly one address argument",
				eip712.ErrInvalidEIP712Type, eip712Type)
		}
		arguments[f.Name] = strings.ToLower(implementationAddress)
	}
	if len(arguments) == 0 {
		return nil, fmt.Errorf("%w: upgrade struct %q carries no address argument",
			eip712.ErrInvalidEIP712Type, eip712Type)
	}
	return arguments, nil
}

// relayWallet fetches the wallet an administrative submission relays through;
// its address is both the operation's account and the EIP-712 verifying
// contract.
func (c *Client) relayWallet(ctx context.Context, walletID uuid.UUID) (*apiClient.Wallet, error) {
	wallet, err := c.Get(ctx, walletID)
	if err != nil {
		return nil, err
	}
	if wallet.Address == "" {
		return nil, ErrWalletAddressMissing
	}
	return wallet, nil
}

// signRelay signs the owner authorization over eip712Type and arguments, packs
// the authorized call with pack, and signs the zero-value self-call operation
// that relays it. pack is the only part that differs between administrative
// flows.
func (c *Client) signRelay(
	ctx context.Context,
	wallet *apiClient.Wallet,
	eip712Type string,
	arguments map[string]any,
	opts AdminOptions,
	pack func(opID, deadline *big.Int, sig []byte) ([]byte, error),
) (apiClient.AdminAuthorization, apiClient.SignedAdminOperation, error) {
	var (
		noAuth apiClient.AdminAuthorization
		noOp   apiClient.SignedAdminOperation
		err    error
	)
	walletAddress := common.HexToAddress(wallet.Address)

	authOpID := opts.AuthorizationOpID
	if authOpID == nil {
		if authOpID, err = randomUint256(); err != nil {
			return noAuth, noOp, err
		}
	}
	operationOpID := opts.OperationOpID
	if operationOpID == nil {
		if operationOpID, err = randomUint256(); err != nil {
			return noAuth, noOp, err
		}
	}
	deadlineUnix := opts.Deadline.Unix()
	deadline := big.NewInt(deadlineUnix)

	// The packer's argument checks are stricter than the EIP-712 encoder's, so
	// run them with a placeholder signature before the owner signs: a rejection
	// after signing would leave a live authorization behind an error.
	if _, err = pack(authOpID, deadline, nil); err != nil {
		return noAuth, noOp, err
	}

	handler, err := eip712.NewHandler(&eip712.Options{Logger: c.logger})
	if err != nil {
		return noAuth, noOp, err
	}
	_, authSig, err := handler.SignAdminAuthorization(ctx, &eip712.AdminAuthorization{
		EIP712Type: eip712Type,
		Arguments:  arguments,
		OpID:       authOpID,
		Deadline:   deadline,
	}, opts.OwnerSigner, walletAddress, wallet.ChainSelector)
	if err != nil {
		return noAuth, noOp, err
	}

	calldata, err := pack(authOpID, deadline, authSig)
	if err != nil {
		return noAuth, noOp, err
	}
	opSigner := opts.OperationSigner
	if opSigner == nil {
		opSigner = opts.OwnerSigner
	}
	_, opSig, err := handler.SignOperation(ctx, &transactTypes.Operation{
		ID:       operationOpID,
		Account:  walletAddress,
		Deadline: deadline,
		Transactions: []transactTypes.Transaction{{
			To:    walletAddress,
			Value: big.NewInt(0),
			Data:  calldata,
		}},
	}, opSigner, wallet.ChainSelector)
	if err != nil {
		return noAuth, noOp, err
	}

	return apiClient.AdminAuthorization{
		WalletOperationId: authOpID.String(),
		Deadline:          deadlineUnix,
		Signature:         "0x" + common.Bytes2Hex(authSig),
	}, apiClient.SignedAdminOperation{
		Deadline:          deadlineUnix,
		Signature:         "0x" + common.Bytes2Hex(opSig),
		WalletOperationId: operationOpID.String(),
		Transactions: []apiClient.AdminTransactionRequest{{
			To:    wallet.Address,
			Value: "0",
			Data:  "0x" + common.Bytes2Hex(calldata),
		}},
	}, nil
}

// awaitOutcome polls get until outcome reports a terminal state or the timeout
// elapses, mapping failed and expired to the flow's sentinels. Non-positive
// pollInterval and pollTimeout default to 1s and 5 minutes. An error wraps
// [ErrAwaitTimeout] exactly when pollTimeout elapsed, whether mid-request or
// between polls; a cancelled parent context is returned as is.
func awaitOutcome[T any](
	ctx context.Context,
	pollInterval, pollTimeout time.Duration,
	get func(context.Context) (*T, error),
	outcome func(*T) (apiClient.WalletActionOutcome, *string),
	errFailed, errExpired error,
) (*T, error) {
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	if pollTimeout <= 0 {
		pollTimeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeoutCause(ctx, pollTimeout, ErrAwaitTimeout)
	defer cancel()
	timedOut := func(err error) error {
		if errors.Is(context.Cause(ctx), ErrAwaitTimeout) {
			return fmt.Errorf("%w: %w", ErrAwaitTimeout, err)
		}
		return err
	}

	for {
		res, err := get(ctx)
		if err != nil {
			return nil, timedOut(err)
		}
		state, failureReason := outcome(res)
		switch state {
		case apiClient.WalletActionOutcomePending:
			// Not settled yet: keep polling.
		case apiClient.WalletActionOutcomeSucceeded:
			return res, nil
		case apiClient.WalletActionOutcomeFailed:
			reason := ""
			if failureReason != nil {
				reason = *failureReason
			}
			return res, fmt.Errorf("%w: %s", errFailed, reason)
		case apiClient.WalletActionOutcomeExpired:
			return res, errExpired
		}

		select {
		case <-ctx.Done():
			return nil, timedOut(ctx.Err())
		case <-time.After(pollInterval):
		}
	}
}

// randomUint256 draws a uniformly random uint256 for caller-chosen operation
// namespaces. Constructing an authorization never requires reading chain state.
func randomUint256() (*big.Int, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("failed to draw random operation id: %w", err)
	}
	return new(big.Int).SetBytes(b), nil
}
