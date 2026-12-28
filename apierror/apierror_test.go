package apierror_test

import (
	"errors"
	"log/slog"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiClient "github.com/smartcontractkit/crec-api-go/client"

	"github.com/smartcontractkit/crec-sdk/apierror"
)

func TestApierror_FromApplicationError(t *testing.T) {
	tests := []struct {
		name    string
		appErr  *apiClient.ApplicationError
		wantErr error
	}{
		{
			name:    "nil application error returns nil",
			appErr:  nil,
			wantErr: nil,
		},
		{
			name:    "organization not found maps to sentinel",
			appErr:  &apiClient.ApplicationError{Type: apiClient.ORGANIZATIONNOTFOUND, Message: "organization not found"},
			wantErr: apierror.ErrOrganizationNotFound,
		},
		{
			name:    "permission denied maps to sentinel",
			appErr:  &apiClient.ApplicationError{Type: apiClient.PERMISSIONDENIED, Message: "principal lacks permission crec:wallet:create"},
			wantErr: apierror.ErrPermissionDenied,
		},
		{
			name:    "unknown future type degrades to nil",
			appErr:  &apiClient.ApplicationError{Type: "SOME_FUTURE_TYPE", Message: "new"},
			wantErr: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := apierror.FromApplicationError(tt.appErr)

			if tt.wantErr == nil {
				assert.NoError(t, got)
				return
			}
			assert.ErrorIs(t, got, tt.wantErr)
		})
	}
}

func TestApierror_NotFound(t *testing.T) {
	channelCode := apiClient.ApplicationErrorCodeChannelNotFound
	walletCode := apiClient.ApplicationErrorCodeWalletNotFound
	operationCode := apiClient.ApplicationErrorCodeOperationNotFound
	watcherCode := apiClient.ApplicationErrorCodeWatcherNotFound
	queryCode := apiClient.ApplicationErrorCodeQueryNotFound
	typeVersionCode := apiClient.ApplicationErrorCodeWalletTypeVersionNotFound
	upgradeCode := apiClient.ApplicationErrorCodeWalletUpgradeNotFound
	adminOperationCode := apiClient.ApplicationErrorCodeWalletAdminOperationNotFound
	futureCode := apiClient.ApplicationErrorCode("SOME_FUTURE_NOT_FOUND")

	tests := []struct {
		name    string
		appErr  *apiClient.ApplicationError
		wantErr error
	}{
		{name: "nil application error returns nil", appErr: nil, wantErr: nil},
		{name: "nil code returns nil", appErr: &apiClient.ApplicationError{Type: apiClient.NOTFOUND}, wantErr: nil},
		{name: "channel", appErr: &apiClient.ApplicationError{Code: &channelCode}, wantErr: apierror.ErrChannelNotFound},
		{name: "wallet", appErr: &apiClient.ApplicationError{Code: &walletCode}, wantErr: apierror.ErrWalletNotFound},
		{name: "operation", appErr: &apiClient.ApplicationError{Code: &operationCode}, wantErr: apierror.ErrOperationNotFound},
		{name: "watcher", appErr: &apiClient.ApplicationError{Code: &watcherCode}, wantErr: apierror.ErrWatcherNotFound},
		{name: "query", appErr: &apiClient.ApplicationError{Code: &queryCode}, wantErr: apierror.ErrQueryNotFound},
		{name: "wallet type version", appErr: &apiClient.ApplicationError{Code: &typeVersionCode}, wantErr: apierror.ErrWalletTypeVersionNotFound},
		{name: "wallet upgrade", appErr: &apiClient.ApplicationError{Code: &upgradeCode}, wantErr: apierror.ErrWalletUpgradeNotFound},
		{name: "wallet admin operation", appErr: &apiClient.ApplicationError{Code: &adminOperationCode}, wantErr: apierror.ErrWalletAdminOperationNotFound},
		{name: "unknown future code degrades to nil", appErr: &apiClient.ApplicationError{Code: &futureCode}, wantErr: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := apierror.NotFound(tt.appErr)

			if tt.wantErr == nil {
				assert.NoError(t, got)
				return
			}
			assert.ErrorIs(t, got, tt.wantErr)
		})
	}
}

func TestApierror_WrapNotFound(t *testing.T) {
	opErr := errors.New("failed to get watcher")
	channelCode := apiClient.ApplicationErrorCodeChannelNotFound
	futureCode := apiClient.ApplicationErrorCode("SOME_FUTURE_NOT_FOUND")
	detail := "channel ID abc, watcher ID def"

	t.Run("recognized code wraps opErr with typed sentinel and server message", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Code: &channelCode, Message: "channel with ID abc not found"}
		err := apierror.WrapNotFound(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrChannelNotFound)
		require.NotErrorIs(t, err, apierror.ErrWatcherNotFound)
		assert.Contains(t, err.Error(), "channel with ID abc not found")
		assert.NotContains(t, err.Error(), detail)
	})

	t.Run("recognized code uses detail when server message is empty", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Code: &channelCode}
		err := apierror.WrapNotFound(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrChannelNotFound)
		assert.Contains(t, err.Error(), detail)
	})

	t.Run("missing code returns only opErr with server message", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Type: apiClient.NOTFOUND, Message: "not found"}
		err := apierror.WrapNotFound(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.NotErrorIs(t, err, apierror.ErrWatcherNotFound)
		require.NotErrorIs(t, err, apierror.ErrChannelNotFound)
		assert.Contains(t, err.Error(), "not found")
		assert.NotContains(t, err.Error(), detail)
	})

	t.Run("missing code uses detail when server message is empty", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Type: apiClient.NOTFOUND}
		err := apierror.WrapNotFound(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.NotErrorIs(t, err, apierror.ErrWatcherNotFound)
		assert.Contains(t, err.Error(), detail)
	})

	t.Run("unknown future code returns only opErr with detail", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Code: &futureCode}
		err := apierror.WrapNotFound(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.NotErrorIs(t, err, apierror.ErrWatcherNotFound)
		require.NotErrorIs(t, err, apierror.ErrChannelNotFound)
		assert.Contains(t, err.Error(), detail)
	})

	t.Run("nil application error uses detail without panicking", func(t *testing.T) {
		err := apierror.WrapNotFound(nil, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.NotErrorIs(t, err, apierror.ErrWatcherNotFound)
		assert.Contains(t, err.Error(), detail)
	})
}

func TestApierror_WrapChannelNotFound(t *testing.T) {
	opErr := errors.New("failed to list watchers")
	detail := "channel ID abc"

	t.Run("wraps opErr with channel sentinel and server message", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Message: "channel with ID abc not found"}
		err := apierror.WrapChannelNotFound(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrChannelNotFound)
		assert.Contains(t, err.Error(), "channel with ID abc not found")
	})

	t.Run("uses detail when server message is empty", func(t *testing.T) {
		err := apierror.WrapChannelNotFound(nil, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrChannelNotFound)
		assert.Contains(t, err.Error(), detail)
	})
}

func TestApierror_NotFoundWarnMessage(t *testing.T) {
	channelCode := apiClient.ApplicationErrorCodeChannelNotFound

	t.Run("uses code when present", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Code: &channelCode}
		msg := apierror.NotFoundWarnMessage(appErr, "getting operation", nil)
		assert.Equal(t, "channel not found when getting operation", msg)
	})

	t.Run("uses fallback for single-cause endpoints without code", func(t *testing.T) {
		msg := apierror.NotFoundWarnMessage(nil, "listing watchers", apierror.ErrChannelNotFound)
		assert.Equal(t, "channel not found when listing watchers", msg)
	})

	t.Run("generic when no code and no fallback", func(t *testing.T) {
		msg := apierror.NotFoundWarnMessage(nil, "creating operation", nil)
		assert.Equal(t, "Resource not found when creating operation", msg)
	})
}

func TestApierror_NotFoundCode(t *testing.T) {
	channelCode := apiClient.ApplicationErrorCodeChannelNotFound
	assert.Empty(t, apierror.NotFoundCode(nil))
	assert.Equal(t, "CHANNEL_NOT_FOUND", apierror.NotFoundCode(&apiClient.ApplicationError{Code: &channelCode}))
}

func TestApierror_Wrap(t *testing.T) {
	opErr := errors.New("operation failed")

	t.Run("mapped sentinel wraps opErr", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Type: apiClient.ORGANIZATIONNOTFOUND, Message: "organization not found"}
		err := apierror.Wrap(appErr, opErr, http.StatusUnauthorized)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrOrganizationNotFound)
		assert.NotErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
	})

	t.Run("permission denied wraps opErr", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Type: apiClient.PERMISSIONDENIED, Message: "principal lacks permission crec:wallet:create"}
		err := apierror.Wrap(appErr, opErr, http.StatusForbidden)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrPermissionDenied)
		assert.NotErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
	})

	t.Run("unmapped type falls back to unexpected-status error", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Type: "SOME_FUTURE_TYPE", Message: "new"}
		err := apierror.Wrap(appErr, opErr, http.StatusUnauthorized)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
		assert.NotErrorIs(t, err, apierror.ErrOrganizationNotFound)
	})

	t.Run("nil application error falls back to unexpected-status error", func(t *testing.T) {
		err := apierror.Wrap(nil, opErr, http.StatusUnauthorized)

		require.ErrorIs(t, err, opErr)
		assert.ErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
	})
}

func TestApierror_HandleErrorStatus(t *testing.T) {
	opErr := errors.New("failed to create wallet")
	logger := slog.New(slog.DiscardHandler)

	t.Run("403 with PERMISSION_DENIED wraps with ErrPermissionDenied", func(t *testing.T) {
		json403 := &apiClient.ApplicationError{Type: apiClient.PERMISSIONDENIED, Message: "principal lacks permission crec:wallet:create"}
		err := apierror.HandleErrorStatus(http.StatusForbidden, nil, json403, opErr, "creating wallet", []byte("body"), logger)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrPermissionDenied)
		assert.NotErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
	})

	t.Run("401 with ORGANIZATION_NOT_FOUND wraps with ErrOrganizationNotFound", func(t *testing.T) {
		json401 := &apiClient.ApplicationError{Type: apiClient.ORGANIZATIONNOTFOUND, Message: "organization not found"}
		err := apierror.HandleErrorStatus(http.StatusUnauthorized, json401, nil, opErr, "creating wallet", []byte("body"), logger)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrOrganizationNotFound)
		assert.NotErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
	})

	t.Run("401 with unmapped type falls back to ErrUnexpectedStatusCode", func(t *testing.T) {
		json401 := &apiClient.ApplicationError{Type: "SOME_FUTURE_TYPE", Message: "new"}
		err := apierror.HandleErrorStatus(http.StatusUnauthorized, json401, nil, opErr, "creating wallet", []byte("body"), logger)

		require.ErrorIs(t, err, opErr)
		assert.ErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
	})

	t.Run("500 falls back to ErrUnexpectedStatusCode", func(t *testing.T) {
		err := apierror.HandleErrorStatus(http.StatusInternalServerError, nil, nil, opErr, "creating wallet", []byte("body"), logger)

		require.ErrorIs(t, err, opErr)
		assert.ErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
	})

	t.Run("nil json401 and json403 do not panic", func(t *testing.T) {
		err := apierror.HandleErrorStatus(http.StatusUnauthorized, nil, nil, opErr, "creating wallet", nil, logger)
		require.ErrorIs(t, err, opErr)
		assert.ErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
	})
}

func TestApierror_Conflict(t *testing.T) {
	channelCode := apiClient.ApplicationErrorCodeChannelAlreadyExists
	walletCode := apiClient.ApplicationErrorCodeWalletAlreadyExists
	watcherCode := apiClient.ApplicationErrorCodeWatcherAlreadyExists
	idempotencyCode := apiClient.ApplicationErrorCodeIdempotencyKeyMismatch
	notFinalizableCode := apiClient.ApplicationErrorCodeOperationNotFinalizable
	notCancellableCode := apiClient.ApplicationErrorCodeOperationNotCancellable
	deadlineCode := apiClient.ApplicationErrorCodeOperationDeadlineElapsed
	archivedCode := apiClient.ApplicationErrorCodeWalletAlreadyArchived
	notReadyCode := apiClient.ApplicationErrorCodeWalletNotReady
	chainUnavailableCode := apiClient.ApplicationErrorCodeChainUnavailable
	upgradeInProgressCode := apiClient.ApplicationErrorCodeWalletUpgradeInProgress
	notUpgradeableCode := apiClient.ApplicationErrorCodeWalletNotUpgradeable
	targetRecordedCode := apiClient.ApplicationErrorCodeWalletUpgradeTargetAlreadyRecorded
	versionDeprecatedCode := apiClient.ApplicationErrorCodeWalletTypeVersionDeprecated
	versionNotDeployedCode := apiClient.ApplicationErrorCodeWalletTypeVersionNotDeployed
	capabilityNotSupportedCode := apiClient.ApplicationErrorCodeWalletCapabilityNotSupported
	adminOpInProgressCode := apiClient.ApplicationErrorCodeWalletAdminOperationInProgress
	resourceVersionCode := apiClient.ApplicationErrorCodeResourceVersionConflict
	futureCode := apiClient.ApplicationErrorCode("SOME_FUTURE_CONFLICT")

	tests := []struct {
		name    string
		appErr  *apiClient.ApplicationError
		wantErr error
	}{
		{name: "nil application error returns nil", appErr: nil, wantErr: nil},
		{name: "nil code returns nil", appErr: &apiClient.ApplicationError{Type: apiClient.CONFLICT}, wantErr: nil},
		{name: "channel", appErr: &apiClient.ApplicationError{Code: &channelCode}, wantErr: apierror.ErrChannelAlreadyExists},
		{name: "wallet", appErr: &apiClient.ApplicationError{Code: &walletCode}, wantErr: apierror.ErrWalletAlreadyExists},
		{name: "watcher", appErr: &apiClient.ApplicationError{Code: &watcherCode}, wantErr: apierror.ErrWatcherAlreadyExists},
		{name: "idempotency", appErr: &apiClient.ApplicationError{Code: &idempotencyCode}, wantErr: apierror.ErrIdempotencyKeyMismatch},
		{name: "not finalizable", appErr: &apiClient.ApplicationError{Code: &notFinalizableCode}, wantErr: apierror.ErrOperationNotFinalizable},
		{name: "not cancellable", appErr: &apiClient.ApplicationError{Code: &notCancellableCode}, wantErr: apierror.ErrOperationNotCancellable},
		{name: "deadline elapsed", appErr: &apiClient.ApplicationError{Code: &deadlineCode}, wantErr: apierror.ErrOperationDeadlineElapsed},
		{name: "already archived", appErr: &apiClient.ApplicationError{Code: &archivedCode}, wantErr: apierror.ErrWalletAlreadyArchived},
		{name: "not ready", appErr: &apiClient.ApplicationError{Code: &notReadyCode}, wantErr: apierror.ErrWalletNotReady},
		{name: "chain unavailable", appErr: &apiClient.ApplicationError{Code: &chainUnavailableCode}, wantErr: apierror.ErrChainUnavailable},
		{name: "upgrade in progress", appErr: &apiClient.ApplicationError{Code: &upgradeInProgressCode}, wantErr: apierror.ErrWalletUpgradeInProgress},
		{name: "not upgradeable", appErr: &apiClient.ApplicationError{Code: &notUpgradeableCode}, wantErr: apierror.ErrWalletNotUpgradeable},
		{name: "target already recorded", appErr: &apiClient.ApplicationError{Code: &targetRecordedCode}, wantErr: apierror.ErrWalletUpgradeTargetAlreadyRecorded},
		{name: "version deprecated", appErr: &apiClient.ApplicationError{Code: &versionDeprecatedCode}, wantErr: apierror.ErrWalletTypeVersionDeprecated},
		{name: "version not deployed", appErr: &apiClient.ApplicationError{Code: &versionNotDeployedCode}, wantErr: apierror.ErrWalletTypeVersionNotDeployed},
		{name: "capability not supported", appErr: &apiClient.ApplicationError{Code: &capabilityNotSupportedCode}, wantErr: apierror.ErrWalletCapabilityNotSupported},
		{name: "admin operation in progress", appErr: &apiClient.ApplicationError{Code: &adminOpInProgressCode}, wantErr: apierror.ErrWalletAdminOperationInProgress},
		{name: "resource version conflict", appErr: &apiClient.ApplicationError{Code: &resourceVersionCode}, wantErr: apierror.ErrResourceVersionConflict},
		{name: "unknown future code degrades to nil", appErr: &apiClient.ApplicationError{Code: &futureCode}, wantErr: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := apierror.Conflict(tt.appErr)

			if tt.wantErr == nil {
				assert.NoError(t, got)
				return
			}
			assert.ErrorIs(t, got, tt.wantErr)
		})
	}
}

func TestApierror_WrapConflict(t *testing.T) {
	opErr := errors.New("failed to create channel")
	channelCode := apiClient.ApplicationErrorCodeChannelAlreadyExists
	futureCode := apiClient.ApplicationErrorCode("SOME_FUTURE_CONFLICT")
	detail := "name my-channel"

	t.Run("recognized code wraps opErr with typed sentinel and server message", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Code: &channelCode, Message: "channel already exists"}
		err := apierror.WrapConflict(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.ErrorIs(t, err, apierror.ErrChannelAlreadyExists)
		require.NotErrorIs(t, err, apierror.ErrWalletAlreadyExists)
		assert.Contains(t, err.Error(), "channel already exists")
		assert.NotContains(t, err.Error(), detail)
	})

	t.Run("missing code returns only opErr with server message", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Type: apiClient.CONFLICT, Message: "conflict"}
		err := apierror.WrapConflict(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.NotErrorIs(t, err, apierror.ErrChannelAlreadyExists)
		assert.Contains(t, err.Error(), "conflict")
	})

	t.Run("unknown future code returns only opErr with detail", func(t *testing.T) {
		appErr := &apiClient.ApplicationError{Code: &futureCode}
		err := apierror.WrapConflict(appErr, opErr, detail)

		require.ErrorIs(t, err, opErr)
		require.NotErrorIs(t, err, apierror.ErrChannelAlreadyExists)
		assert.Contains(t, err.Error(), detail)
	})

	t.Run("nil application error uses detail without panicking", func(t *testing.T) {
		err := apierror.WrapConflict(nil, opErr, detail)

		require.ErrorIs(t, err, opErr)
		assert.Contains(t, err.Error(), detail)
	})
}

func TestApierror_ConflictCode(t *testing.T) {
	channelCode := apiClient.ApplicationErrorCodeChannelAlreadyExists
	assert.Empty(t, apierror.ConflictCode(nil))
	assert.Equal(t, "CHANNEL_ALREADY_EXISTS", apierror.ConflictCode(&apiClient.ApplicationError{Code: &channelCode}))
}

func TestValidation_MapsChannelArchivedCode(t *testing.T) {
	code := apiClient.ApplicationErrorCodeChannelArchived
	appErr := &apiClient.ApplicationError{
		Type:    apiClient.VALIDATIONERROR,
		Code:    &code,
		Message: "cannot create operations on an archived channel",
	}

	assert.ErrorIs(t, apierror.Validation(appErr), apierror.ErrChannelArchived)
}

func TestValidation_UnknownCodeOrMissingCodeReturnsNil(t *testing.T) {
	unknown := apiClient.ApplicationErrorCode("SOME_FUTURE_CODE")
	assert.NoError(t, apierror.Validation(&apiClient.ApplicationError{Type: apiClient.VALIDATIONERROR, Code: &unknown}))
	assert.NoError(t, apierror.Validation(&apiClient.ApplicationError{Type: apiClient.VALIDATIONERROR}))
}

func TestWrapValidation_NoCodeMapsToValidation(t *testing.T) {
	opErr := errors.New("failed to create operation")
	wrapped := apierror.WrapValidation(&apiClient.ApplicationError{Type: apiClient.VALIDATIONERROR}, opErr)

	require.ErrorIs(t, wrapped, opErr)
	require.ErrorIs(t, wrapped, apierror.ErrValidation)
	assert.NotErrorIs(t, wrapped, apierror.ErrChannelArchived)
}

func TestWrapValidation_BodylessKeepsUnexpectedStatus(t *testing.T) {
	opErr := errors.New("failed to create operation")
	wrapped := apierror.WrapValidation(nil, opErr)

	require.ErrorIs(t, wrapped, opErr)
	require.ErrorIs(t, wrapped, apierror.ErrUnexpectedStatusCode)
	assert.Contains(t, wrapped.Error(), "status code 400")
}

func TestWrapValidation_MessageOnlyMapsToValidation(t *testing.T) {
	opErr := errors.New("failed to create operation")
	wrapped := apierror.WrapValidation(
		&apiClient.ApplicationError{Type: apiClient.VALIDATIONERROR, Message: "invalid request data"},
		opErr,
	)

	require.ErrorIs(t, wrapped, opErr)
	require.ErrorIs(t, wrapped, apierror.ErrValidation)
	require.NotErrorIs(t, wrapped, apierror.ErrChannelArchived)
	assert.Contains(t, wrapped.Error(), "invalid request data")
}

func TestApierror_Validation(t *testing.T) {
	channelArchivedCode := apiClient.ApplicationErrorCodeChannelArchived
	upgradePayloadCode := apiClient.ApplicationErrorCodeWalletUpgradePayloadMismatch
	upgradeTypeMismatchCode := apiClient.ApplicationErrorCodeWalletUpgradeTypeMismatch
	adminPayloadCode := apiClient.ApplicationErrorCodeWalletAdminOperationPayloadMismatch
	futureCode := apiClient.ApplicationErrorCode("SOME_FUTURE_VALIDATION")

	tests := []struct {
		name    string
		appErr  *apiClient.ApplicationError
		wantErr error
	}{
		{name: "nil application error returns nil", appErr: nil, wantErr: nil},
		{name: "nil code returns nil", appErr: &apiClient.ApplicationError{Type: apiClient.VALIDATIONERROR}, wantErr: nil},
		{name: "channel archived", appErr: &apiClient.ApplicationError{Code: &channelArchivedCode}, wantErr: apierror.ErrChannelArchived},
		{name: "upgrade payload mismatch", appErr: &apiClient.ApplicationError{Code: &upgradePayloadCode}, wantErr: apierror.ErrWalletUpgradePayloadMismatch},
		{name: "upgrade type mismatch", appErr: &apiClient.ApplicationError{Code: &upgradeTypeMismatchCode}, wantErr: apierror.ErrWalletUpgradeTypeMismatch},
		{name: "admin operation payload mismatch", appErr: &apiClient.ApplicationError{Code: &adminPayloadCode}, wantErr: apierror.ErrWalletAdminOperationPayloadMismatch},
		{name: "unknown future code degrades to nil", appErr: &apiClient.ApplicationError{Code: &futureCode}, wantErr: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := apierror.Validation(tt.appErr)

			if tt.wantErr == nil {
				assert.NoError(t, got)
				return
			}
			assert.ErrorIs(t, got, tt.wantErr)
		})
	}
}
