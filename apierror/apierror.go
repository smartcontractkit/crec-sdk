// Package apierror defines cross-cutting error values that the CREC SDK returns
// when the API responds with a recognizable application-level error.
package apierror

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	apiClient "github.com/smartcontractkit/crec-api-go/client"
)

// ErrOrganizationNotFound is returned when the CREC API reports that the
// authenticated organization is not onboarded in CRE Connect (HTTP 401 with an
// ApplicationError of type ORGANIZATION_NOT_FOUND).
var ErrOrganizationNotFound = errors.New("organization not found")

// ErrPermissionDenied is returned when the CREC API reports that the
// authenticated principal lacks the required permission for the operation
// (HTTP 403 with an ApplicationError of type PERMISSION_DENIED).
var ErrPermissionDenied = errors.New("permission denied")

// Canonical not-found sentinels for HTTP 404 responses. The API disambiguates
// which resource was missing via ApplicationError.code. Packages that assign
// these variables (rather than defining their own) share the same sentinel
// instances so errors.Is works across those packages.
var (
	// ErrChannelNotFound is returned when the channel does not exist.
	ErrChannelNotFound = errors.New("channel not found")
	// ErrWalletNotFound is returned when the referenced wallet does not exist.
	ErrWalletNotFound = errors.New("wallet not found")
	// ErrOperationNotFound is returned when the operation does not exist.
	ErrOperationNotFound = errors.New("operation not found")
	// ErrWatcherNotFound is returned when the watcher does not exist.
	ErrWatcherNotFound = errors.New("watcher not found")
	// ErrQueryNotFound is returned when the query does not exist.
	ErrQueryNotFound = errors.New("query not found")
	// ErrWalletTypeVersionNotFound is returned when no version with the given
	// label is published for the wallet type.
	ErrWalletTypeVersionNotFound = errors.New("wallet type version not found")
	// ErrWalletUpgradeNotFound is returned when the wallet upgrade does not exist.
	ErrWalletUpgradeNotFound = errors.New("wallet upgrade not found")
	// ErrWalletAdminOperationNotFound is returned when the administrative
	// wallet operation does not exist.
	ErrWalletAdminOperationNotFound = errors.New("wallet admin operation not found")
)

// Canonical conflict sentinels for HTTP 409 responses. The API disambiguates
// the cause via ApplicationError.code. Packages that assign these variables
// (rather than defining their own) share the same sentinel instances so
// errors.Is works across those packages.
var (
	ErrChannelAlreadyExists     = errors.New("channel already exists")
	ErrWalletAlreadyExists      = errors.New("wallet already exists")
	ErrWatcherAlreadyExists     = errors.New("watcher already exists")
	ErrIdempotencyKeyMismatch   = errors.New("idempotency key reused with different request")
	ErrOperationNotFinalizable  = errors.New("operation not finalizable")
	ErrOperationNotCancellable  = errors.New("operation not cancellable")
	ErrOperationDeadlineElapsed = errors.New("operation deadline elapsed")
	ErrWalletAlreadyArchived    = errors.New("wallet already archived")
	ErrWalletNotReady           = errors.New("wallet not ready to accept operations")
	ErrChainUnavailable         = errors.New("chain unavailable for wallet creation")
	// ErrWalletUpgradeInProgress is returned when an upgrade is already in
	// flight for the wallet.
	ErrWalletUpgradeInProgress = errors.New("wallet upgrade in progress")
	// ErrWalletAdminOperationInProgress is returned when an administrative
	// operation already in flight for the wallet blocks an upgrade.
	ErrWalletAdminOperationInProgress = errors.New("wallet admin operation in progress")
	// ErrWalletNotUpgradeable is returned when the wallet's recorded version
	// cannot be upgraded through CREC.
	ErrWalletNotUpgradeable = errors.New("wallet not upgradeable")
	// ErrWalletUpgradeTargetAlreadyRecorded is returned when the upgrade target
	// is the version the wallet is already recorded on.
	ErrWalletUpgradeTargetAlreadyRecorded = errors.New("wallet upgrade target already recorded")
	// ErrWalletTypeVersionDeprecated is returned when the target version is
	// deprecated and not a supported upgrade target.
	ErrWalletTypeVersionDeprecated = errors.New("wallet type version deprecated")
	// ErrWalletTypeVersionNotDeployed is returned when the target version has
	// no deployment on the wallet's network.
	ErrWalletTypeVersionNotDeployed = errors.New("wallet type version not deployed on network")
	// ErrWalletCapabilityNotSupported is returned when the wallet's recorded
	// version does not publish the named capability.
	ErrWalletCapabilityNotSupported = errors.New("wallet capability not supported")
	// ErrResourceVersionConflict is returned when the resource was modified
	// by another request after the caller last read it.
	ErrResourceVersionConflict = errors.New("resource version conflict")
)

// Validation sentinels for HTTP 400 responses. The API disambiguates the cause
// via ApplicationError.code; un-coded 400s keep the operation error only.
var (
	// ErrChannelArchived is returned when an operation, query, or watcher is
	// created against an archived channel.
	ErrChannelArchived = errors.New("channel archived")
	// ErrWalletUpgradePayloadMismatch is returned when the declared or packed
	// implementation address disagrees with the catalog.
	ErrWalletUpgradePayloadMismatch = errors.New("wallet upgrade payload mismatch")
	// ErrWalletUpgradeTypeMismatch is returned when the target version belongs
	// to a different wallet type.
	ErrWalletUpgradeTypeMismatch = errors.New("wallet upgrade type mismatch")
	// ErrWalletAdminOperationPayloadMismatch is returned when the operation's
	// calldata is not the published capability packed with the submitted
	// arguments and authorization.
	ErrWalletAdminOperationPayloadMismatch = errors.New("wallet admin operation payload mismatch")
	// ErrValidation marks any tenant 400 response; coded causes wrap it
	// alongside their own sentinel.
	ErrValidation = errors.New("validation error")
)

// ErrUnexpectedStatusCode is returned when the API responds with an HTTP status
// the SDK does not handle explicitly.
var ErrUnexpectedStatusCode = errors.New("unexpected status code")

// ErrNilResponse is returned when the API response is nil.
var ErrNilResponse = errors.New("unexpected nil response")

// ErrNilResponseBody is returned when the API response body is nil.
var ErrNilResponseBody = errors.New("unexpected nil response body")

// FromApplicationError maps a known ApplicationError to its canonical SDK
// sentinel error, or returns nil when the error has no dedicated mapping.
func FromApplicationError(appErr *apiClient.ApplicationError) error {
	if appErr == nil {
		return nil
	}

	switch appErr.Type {
	case apiClient.ORGANIZATIONNOTFOUND:
		return ErrOrganizationNotFound
	case apiClient.PERMISSIONDENIED:
		return ErrPermissionDenied
	default:
		return nil
	}
}

// Wrap returns an error wrapping opErr with the canonical sentinel for appErr's
// type. If appErr has no dedicated mapping, it falls back to a generic
// unexpected-status error wrapping [ErrUnexpectedStatusCode] with statusCode
// for diagnostics.
func Wrap(appErr *apiClient.ApplicationError, opErr error, statusCode int) error {
	if mapped := FromApplicationError(appErr); mapped != nil {
		return fmt.Errorf("%w: %w", opErr, mapped)
	}
	return fmt.Errorf("%w: %w (status code %d)", opErr, ErrUnexpectedStatusCode, statusCode)
}

// HandleErrorStatus handles the common HTTP error cases shared across all SDK endpoints.
// Endpoints handle their success and specific cases (404, 409, 429, etc.) in
// their own switch and delegate the remaining cases to this helper via default.
func HandleErrorStatus(
	statusCode int,
	json401, json403 *apiClient.ApplicationError,
	opErr error,
	opDesc string,
	body []byte,
	logger *slog.Logger,
) error {
	switch statusCode {
	case http.StatusForbidden:
		logger.Error("Permission denied when "+opDesc,
			"status_code", statusCode,
			"body", string(body))
		return Wrap(json403, opErr, statusCode)
	case http.StatusUnauthorized:
		logger.Error("Unauthorized when "+opDesc,
			"status_code", statusCode,
			"body", string(body))
		return Wrap(json401, opErr, statusCode)
	default:
		logger.Error("Unexpected status code when "+opDesc,
			"status_code", statusCode,
			"body", string(body))
		return fmt.Errorf("%w: %w (status code %d)", opErr, ErrUnexpectedStatusCode, statusCode)
	}
}

// NotFound maps a 404 ApplicationError to its canonical not-found sentinel based
// on ApplicationError.code, or returns nil when the code is missing or
// unrecognized (forward-compatible for codes added after this SDK release).
func NotFound(appErr *apiClient.ApplicationError) error {
	if appErr == nil || appErr.Code == nil {
		return nil
	}

	switch *appErr.Code {
	case apiClient.ApplicationErrorCodeChannelNotFound:
		return ErrChannelNotFound
	case apiClient.ApplicationErrorCodeWalletNotFound:
		return ErrWalletNotFound
	case apiClient.ApplicationErrorCodeOperationNotFound:
		return ErrOperationNotFound
	case apiClient.ApplicationErrorCodeWatcherNotFound:
		return ErrWatcherNotFound
	case apiClient.ApplicationErrorCodeQueryNotFound:
		return ErrQueryNotFound
	case apiClient.ApplicationErrorCodeWalletTypeVersionNotFound:
		return ErrWalletTypeVersionNotFound
	case apiClient.ApplicationErrorCodeWalletUpgradeNotFound:
		return ErrWalletUpgradeNotFound
	case apiClient.ApplicationErrorCodeWalletAdminOperationNotFound:
		return ErrWalletAdminOperationNotFound
	default:
		return nil
	}
}

// WrapNotFound resolves a 404 ApplicationError to its canonical not-found
// sentinel and wraps it with opErr when ApplicationError.code is recognized.
// When the code is missing or unknown, it returns only opErr so callers are not
// given a wrong typed sentinel. detail is appended when the server message is
// absent (for example channel and resource IDs). Use this only for endpoints
// whose 404 can mean more than one thing; for single-cause endpoints wrap the
// sole sentinel directly.
func WrapNotFound(appErr *apiClient.ApplicationError, opErr error, detail string) error {
	msg := notFoundMessage(appErr, detail)

	if mapped := NotFound(appErr); mapped != nil {
		if msg != "" {
			return fmt.Errorf("%w: %w: %s", opErr, mapped, msg)
		}
		return fmt.Errorf("%w: %w", opErr, mapped)
	}
	if msg != "" {
		return fmt.Errorf("%w: %s", opErr, msg)
	}
	return opErr
}

// WrapChannelNotFound wraps opErr with ErrChannelNotFound for channel-scoped
// endpoints whose 404 can only mean a missing channel. detail is appended when
// the server message is absent.
func WrapChannelNotFound(appErr *apiClient.ApplicationError, opErr error, detail string) error {
	msg := notFoundMessage(appErr, detail)
	if msg != "" {
		return fmt.Errorf("%w: %w: %s", opErr, ErrChannelNotFound, msg)
	}
	return fmt.Errorf("%w: %w", opErr, ErrChannelNotFound)
}

func notFoundMessage(appErr *apiClient.ApplicationError, detail string) string {
	if appErr != nil && appErr.Message != "" {
		return appErr.Message
	}
	return detail
}

// NotFoundCode returns ApplicationError.code as a string, or empty when absent.
func NotFoundCode(appErr *apiClient.ApplicationError) string {
	if appErr == nil || appErr.Code == nil {
		return ""
	}
	return string(*appErr.Code)
}

// Conflict maps a 409 ApplicationError to its canonical conflict sentinel based
// on ApplicationError.code, or returns nil when the code is missing or
// unrecognized (forward-compatible for codes added after this SDK release).
func Conflict(appErr *apiClient.ApplicationError) error {
	if appErr == nil || appErr.Code == nil {
		return nil
	}

	switch *appErr.Code {
	case apiClient.ApplicationErrorCodeChannelAlreadyExists:
		return ErrChannelAlreadyExists
	case apiClient.ApplicationErrorCodeWalletAlreadyExists:
		return ErrWalletAlreadyExists
	case apiClient.ApplicationErrorCodeWatcherAlreadyExists:
		return ErrWatcherAlreadyExists
	case apiClient.ApplicationErrorCodeIdempotencyKeyMismatch:
		return ErrIdempotencyKeyMismatch
	case apiClient.ApplicationErrorCodeOperationNotFinalizable:
		return ErrOperationNotFinalizable
	case apiClient.ApplicationErrorCodeOperationNotCancellable:
		return ErrOperationNotCancellable
	case apiClient.ApplicationErrorCodeOperationDeadlineElapsed:
		return ErrOperationDeadlineElapsed
	case apiClient.ApplicationErrorCodeWalletAlreadyArchived:
		return ErrWalletAlreadyArchived
	case apiClient.ApplicationErrorCodeWalletNotReady:
		return ErrWalletNotReady
	case apiClient.ApplicationErrorCodeChainUnavailable:
		return ErrChainUnavailable
	case apiClient.ApplicationErrorCodeWalletUpgradeInProgress:
		return ErrWalletUpgradeInProgress
	case apiClient.ApplicationErrorCodeWalletAdminOperationInProgress:
		return ErrWalletAdminOperationInProgress
	case apiClient.ApplicationErrorCodeWalletNotUpgradeable:
		return ErrWalletNotUpgradeable
	case apiClient.ApplicationErrorCodeWalletUpgradeTargetAlreadyRecorded:
		return ErrWalletUpgradeTargetAlreadyRecorded
	case apiClient.ApplicationErrorCodeWalletTypeVersionDeprecated:
		return ErrWalletTypeVersionDeprecated
	case apiClient.ApplicationErrorCodeWalletTypeVersionNotDeployed:
		return ErrWalletTypeVersionNotDeployed
	case apiClient.ApplicationErrorCodeWalletCapabilityNotSupported:
		return ErrWalletCapabilityNotSupported
	case apiClient.ApplicationErrorCodeResourceVersionConflict:
		return ErrResourceVersionConflict
	default:
		return nil
	}
}

// WrapConflict resolves a 409 ApplicationError to its canonical conflict
// sentinel and wraps it with opErr when ApplicationError.code is recognized.
// When the code is missing or unknown, it returns only opErr so callers are not
// given a wrong typed sentinel. detail is appended when the server message is
// absent.
func WrapConflict(appErr *apiClient.ApplicationError, opErr error, detail string) error {
	msg := notFoundMessage(appErr, detail)

	if mapped := Conflict(appErr); mapped != nil {
		if msg != "" {
			return fmt.Errorf("%w: %w: %s", opErr, mapped, msg)
		}
		return fmt.Errorf("%w: %w", opErr, mapped)
	}
	if msg != "" {
		return fmt.Errorf("%w: %s", opErr, msg)
	}
	return opErr
}

// ConflictCode returns ApplicationError.code as a string, or empty when absent.
func ConflictCode(appErr *apiClient.ApplicationError) string {
	if appErr == nil || appErr.Code == nil {
		return ""
	}
	return string(*appErr.Code)
}

// Validation maps a 400 ApplicationError to its canonical sentinel based on
// ApplicationError.code, or returns nil when the code is missing or
// unrecognized (forward-compatible for codes added after this SDK release).
func Validation(appErr *apiClient.ApplicationError) error {
	if appErr == nil || appErr.Code == nil {
		return nil
	}

	switch *appErr.Code {
	case apiClient.ApplicationErrorCodeChannelArchived:
		return ErrChannelArchived
	case apiClient.ApplicationErrorCodeWalletUpgradePayloadMismatch:
		return ErrWalletUpgradePayloadMismatch
	case apiClient.ApplicationErrorCodeWalletUpgradeTypeMismatch:
		return ErrWalletUpgradeTypeMismatch
	case apiClient.ApplicationErrorCodeWalletAdminOperationPayloadMismatch:
		return ErrWalletAdminOperationPayloadMismatch
	default:
		return nil
	}
}

// WrapValidation wraps opErr with ErrValidation; when ApplicationError.code is
// recognized the coded sentinel wraps alongside it, so callers can match any
// 400 with ErrValidation and a specific cause with its own sentinel. Only a
// response with no parseable ApplicationError body keeps ErrUnexpectedStatusCode
// and the status code.
func WrapValidation(appErr *apiClient.ApplicationError, opErr error) error {
	if appErr == nil {
		return fmt.Errorf("%w: %w (status code %d)", opErr, ErrUnexpectedStatusCode, http.StatusBadRequest)
	}
	if mapped := Validation(appErr); mapped != nil {
		if appErr.Message != "" {
			return fmt.Errorf("%w: %w: %w: %s", opErr, ErrValidation, mapped, appErr.Message)
		}
		return fmt.Errorf("%w: %w: %w", opErr, ErrValidation, mapped)
	}
	if appErr.Message != "" {
		return fmt.Errorf("%w: %w: %s", opErr, ErrValidation, appErr.Message)
	}
	return fmt.Errorf("%w: %w", opErr, ErrValidation)
}

// ValidationCode returns ApplicationError.code as a string, or empty when absent.
func ValidationCode(appErr *apiClient.ApplicationError) string {
	if appErr == nil || appErr.Code == nil {
		return ""
	}
	return string(*appErr.Code)
}

// NotFoundWarnMessage builds a log message for a 404 response. When
// ApplicationError.code is recognized, the message names that resource; otherwise
// it uses expectedFallback when provided (for single-cause endpoints), or a
// generic label.
func NotFoundWarnMessage(appErr *apiClient.ApplicationError, operationDesc string, expectedFallback error) string {
	if mapped := NotFound(appErr); mapped != nil {
		return mapped.Error() + " when " + operationDesc
	}
	if expectedFallback != nil {
		return expectedFallback.Error() + " when " + operationDesc
	}
	return "Resource not found when " + operationDesc
}
