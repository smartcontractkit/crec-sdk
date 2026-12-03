package transact

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apiClient "github.com/smartcontractkit/crec-api-go/client"

	"github.com/smartcontractkit/crec-sdk/apierror"
)

func setupTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	server := httptest.NewServer(handler)

	// Add API key header to all requests
	apiKeyEditor := func(ctx context.Context, req *http.Request) error {
		req.Header.Set("Authorization", "Apikey test-api-key")
		return nil
	}

	crecAPIClient, err := apiClient.NewClientWithResponses(
		server.URL,
		apiClient.WithRequestEditorFn(apiKeyEditor),
	)
	require.NoError(t, err)

	logger := slog.New(slog.DiscardHandler)
	client, err := NewClient(&Options{
		Logger:     logger,
		CRECClient: crecAPIClient,
	})
	require.NoError(t, err)

	return client, server
}

func TestNewClient(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		crecAPIClient, err := apiClient.NewClientWithResponses("http://localhost:8080")
		require.NoError(t, err)

		logger := slog.New(slog.DiscardHandler)
		client, err := NewClient(&Options{
			Logger:     logger,
			CRECClient: crecAPIClient,
		})

		require.NoError(t, err)
		assert.NotNil(t, client)
		assert.NotNil(t, client.logger)
		assert.NotNil(t, client.crecClient)
	})

	t.Run("NilOptions", func(t *testing.T) {
		client, err := NewClient(nil)

		require.Error(t, err)
		assert.Nil(t, client)
		assert.ErrorIs(t, err, ErrOptionsRequired, "Expected ErrOptionsRequired, got: %v", err)
	})

	t.Run("NilCRECClient", func(t *testing.T) {
		logger := slog.New(slog.DiscardHandler)
		// NewClient now requires CRECClient
		client, err := NewClient(&Options{
			Logger:     logger,
			CRECClient: nil,
		})

		require.Error(t, err)
		assert.Nil(t, client)
		assert.ErrorIs(t, err, ErrCRECClientRequired, "Expected ErrCRECClientRequired, got: %v", err)
	})

	t.Run("DefaultLogger", func(t *testing.T) {
		crecAPIClient, err := apiClient.NewClientWithResponses("http://localhost:8080")
		require.NoError(t, err)

		client, err := NewClient(&Options{
			Logger:     nil,
			CRECClient: crecAPIClient,
		})

		require.NoError(t, err)
		assert.NotNil(t, client)
		assert.NotNil(t, client.logger)
	})
}

func TestClient_CreateOperation(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		channelID := uuid.New()
		operationID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			expectedPath := "/channels/" + channelID.String() + "/operations"
			assert.Equal(t, expectedPath, r.URL.Path)
			assert.Equal(t, "POST", r.Method)
			assert.Equal(t, "Apikey test-api-key", r.Header.Get("Authorization"))

			// Read and validate request body
			body, err := io.ReadAll(r.Body)
			assert.NoError(t, err)

			var createReq apiClient.CreateOperation
			err = json.Unmarshal(body, &createReq)
			assert.NoError(t, err)
			assert.Equal(t, "1337", createReq.ChainSelector)
			assert.Equal(t, "0x1234", createReq.Address)
			assert.Equal(t, "op-123", createReq.WalletOperationId)
			assert.Len(t, createReq.Transactions, 1)

			// Return success response
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			response := apiClient.OperationResponse{
				OperationId: operationID,
			}
			assert.NoError(t, json.NewEncoder(w).Encode(response))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		returnedOperationID, err := client.CreateOperation(context.Background(), CreateOperationInput{
			ChannelID:         channelID,
			ChainSelector:     "1337",
			Address:           "0x1234",
			WalletOperationID: "op-123",
			Transactions: []TransactionRequest{
				{
					To:    "0x5678",
					Value: "0",
					Data:  "0xabcd",
				},
			},
			Signature: "0xsignature",
		})

		require.NoError(t, err)
		assert.NotNil(t, returnedOperationID)
		assert.Equal(t, operationID, *returnedOperationID)
	})

	t.Run("ArchivedChannel", func(t *testing.T) {
		channelID := uuid.New()
		archivedCode := apiClient.ApplicationErrorCodeChannelArchived

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			assert.NoError(t, json.NewEncoder(w).Encode(apiClient.ApplicationError{
				Type:    apiClient.VALIDATIONERROR,
				Code:    &archivedCode,
				Message: "cannot create operations on an archived channel",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		_, err := client.CreateOperation(context.Background(), CreateOperationInput{
			ChannelID:         channelID,
			ChainSelector:     "1337",
			Address:           "0x1234",
			WalletOperationID: "op-123",
			Transactions: []TransactionRequest{
				{To: "0x5678", Value: "0", Data: "0xabcd"},
			},
			Signature: "0xsignature",
		})

		require.Error(t, err)
		require.ErrorIs(t, err, ErrCreateOperation, "expected ErrCreateOperation, got: %v", err)
		require.ErrorIs(t, err, apierror.ErrValidation, "expected ErrValidation, got: %v", err)
		require.ErrorIs(t, err, ErrChannelArchived, "expected ErrChannelArchived, got: %v", err)
	})

	t.Run("BadRequestVariants", func(t *testing.T) {
		channelID := uuid.New()
		input := CreateOperationInput{
			ChannelID:         channelID,
			ChainSelector:     "1337",
			Address:           "0x1234",
			WalletOperationID: "op-123",
			Transactions: []TransactionRequest{
				{To: "0x5678", Value: "0", Data: "0xabcd"},
			},
			Signature: "0xsignature",
		}

		t.Run("MessageOnlyMapsToValidation", func(t *testing.T) {
			handler := func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				assert.NoError(t, json.NewEncoder(w).Encode(apiClient.ApplicationError{
					Type:    apiClient.VALIDATIONERROR,
					Message: "invalid operation data",
				}))
			}

			client, server := setupTestClient(t, handler)
			defer server.Close()

			_, err := client.CreateOperation(context.Background(), input)

			require.Error(t, err)
			require.ErrorIs(t, err, ErrCreateOperation)
			require.ErrorIs(t, err, apierror.ErrValidation)
			require.NotErrorIs(t, err, ErrChannelArchived)
			assert.Contains(t, err.Error(), "invalid operation data")
		})

		t.Run("BodylessKeepsUnexpectedStatus", func(t *testing.T) {
			handler := func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
			}

			client, server := setupTestClient(t, handler)
			defer server.Close()

			_, err := client.CreateOperation(context.Background(), input)

			require.Error(t, err)
			require.ErrorIs(t, err, ErrCreateOperation)
			require.ErrorIs(t, err, apierror.ErrUnexpectedStatusCode)
			assert.Contains(t, err.Error(), "status code 400")
		})
	})

	t.Run("ValidationErrors", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			t.Fatal("Should not make request with invalid input")
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		testCases := []struct {
			name          string
			input         CreateOperationInput
			expectedError error
		}{
			{
				name: "EmptyChannelID",
				input: CreateOperationInput{
					ChannelID:         uuid.Nil,
					ChainSelector:     "1337",
					Address:           "0x1234",
					WalletOperationID: "op-123",
					Transactions:      []TransactionRequest{{To: "0x5678", Value: "0", Data: "0xabcd"}},
					Signature:         "0xsig",
				},
				expectedError: ErrChannelIDRequired,
			},
			{
				name: "EmptyChainSelector",
				input: CreateOperationInput{
					ChannelID:         uuid.New(),
					ChainSelector:     "0",
					Address:           "0x1234",
					WalletOperationID: "op-123",
					Transactions:      []TransactionRequest{{To: "0x5678", Value: "0", Data: "0xabcd"}},
					Signature:         "0xsig",
				},
				expectedError: ErrChainSelectorRequired,
			},
			{
				name: "EmptyAddress",
				input: CreateOperationInput{
					ChannelID:         uuid.New(),
					ChainSelector:     "1337",
					Address:           "",
					WalletOperationID: "op-123",
					Transactions:      []TransactionRequest{{To: "0x5678", Value: "0", Data: "0xabcd"}},
					Signature:         "0xsig",
				},
				expectedError: ErrAddressRequired,
			},
			{
				name: "EmptyWalletOperationID",
				input: CreateOperationInput{
					ChannelID:         uuid.New(),
					ChainSelector:     "1337",
					Address:           "0x1234",
					WalletOperationID: "",
					Transactions:      []TransactionRequest{{To: "0x5678", Value: "0", Data: "0xabcd"}},
					Signature:         "0xsig",
				},
				expectedError: ErrWalletOperationIDRequired,
			},
			{
				name: "EmptyTransactions",
				input: CreateOperationInput{
					ChannelID:         uuid.New(),
					ChainSelector:     "1337",
					Address:           "0x1234",
					WalletOperationID: "op-123",
					Transactions:      []TransactionRequest{},
					Signature:         "0xsig",
				},
				expectedError: ErrAtLeastOneTransactionRequired,
			},
			{
				name: "EmptySignature",
				input: CreateOperationInput{
					ChannelID:         uuid.New(),
					ChainSelector:     "1337",
					Address:           "0x1234",
					WalletOperationID: "op-123",
					Transactions:      []TransactionRequest{{To: "0x5678", Value: "0", Data: "0xabcd"}},
					Signature:         "",
				},
				expectedError: ErrSignatureRequired,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				opID, err := client.CreateOperation(context.Background(), tc.input)

				require.Error(t, err)
				assert.Nil(t, opID)
				assert.ErrorIs(t, err, tc.expectedError, "Expected %v, got: %v", tc.expectedError, err)
			})
		}
	})

	t.Run("ChannelNotFound", func(t *testing.T) {
		channelID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{
				"message": "channel with ID " + channelID.String() + " not found",
				"type":    "NOT_FOUND",
				"code":    "CHANNEL_NOT_FOUND",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		opID, err := client.CreateOperation(context.Background(), CreateOperationInput{
			ChannelID:         channelID,
			ChainSelector:     "1337",
			Address:           "0x1234",
			WalletOperationID: "op-123",
			Transactions: []TransactionRequest{
				{To: "0x5678", Value: "0", Data: "0xabcd"},
			},
			Signature: "0xsig",
		})

		require.Error(t, err)
		assert.Nil(t, opID)
		require.ErrorIs(t, err, ErrChannelNotFound, "Expected ErrChannelNotFound, got: %v", err)
		assert.Contains(t, err.Error(), "channel with ID")
	})

	t.Run("WalletNotFound", func(t *testing.T) {
		channelID := uuid.New()
		walletMsg := "wallet with address 0xF8dD123456789012345678901234567890123456 and chain_selector 16015286601757825753 not found"

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{
				"message": walletMsg,
				"type":    "NOT_FOUND",
				"code":    "WALLET_NOT_FOUND",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		opID, err := client.CreateOperation(context.Background(), CreateOperationInput{
			ChannelID:         channelID,
			ChainSelector:     "16015286601757825753",
			Address:           "0xF8dD123456789012345678901234567890123456",
			WalletOperationID: "op-123",
			Transactions: []TransactionRequest{
				{To: "0x5678", Value: "0", Data: "0xabcd"},
			},
			Signature: "0xsig",
		})

		require.Error(t, err)
		assert.Nil(t, opID)
		require.ErrorIs(t, err, ErrWalletNotFound, "Expected ErrWalletNotFound, got: %v", err)
		assert.Contains(t, err.Error(), walletMsg)
	})

	t.Run("Conflict", func(t *testing.T) {
		channelID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{
				"message": "conflict error: cannot create operations on an archived wallet",
				"type":    "CONFLICT",
				"code":    "WALLET_ALREADY_ARCHIVED",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		opID, err := client.CreateOperation(context.Background(), CreateOperationInput{
			ChannelID:         channelID,
			ChainSelector:     "1337",
			Address:           "0x1234",
			WalletOperationID: "op-123",
			Transactions: []TransactionRequest{
				{To: "0x5678", Value: "0", Data: "0xabcd"},
			},
			Signature: "0xsig",
		})

		require.Error(t, err)
		assert.Nil(t, opID)
		require.ErrorIs(t, err, ErrCreateOperation, "Expected ErrCreateOperation, got: %v", err)
		assert.ErrorIs(t, err, apierror.ErrWalletAlreadyArchived, "Expected apierror.ErrWalletAlreadyArchived, got: %v", err)
	})

	t.Run("BadRequest", func(t *testing.T) {
		channelID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			assert.NoError(t, json.NewEncoder(w).Encode(apiClient.ApplicationError{
				Type:    apiClient.VALIDATIONERROR,
				Message: "Invalid operation data",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		opID, err := client.CreateOperation(context.Background(), CreateOperationInput{
			ChannelID:         channelID,
			ChainSelector:     "1337",
			Address:           "0x1234",
			WalletOperationID: "op-123",
			Transactions: []TransactionRequest{
				{To: "0x5678", Value: "0", Data: "0xabcd"},
			},
			Signature: "0xsig",
		})

		require.Error(t, err)
		assert.Nil(t, opID)
		require.ErrorIs(t, err, ErrCreateOperation, "Expected ErrCreateOperation, got: %v", err)
		require.ErrorIs(t, err, apierror.ErrValidation, "Expected apierror.ErrValidation, got: %v", err)
		assert.NotErrorIs(t, err, apierror.ErrChannelArchived, "a 400 without a code must not map to a code sentinel, got: %v", err)
	})
}

func TestClient_GetOperation(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		channelID := uuid.New()
		operationID := uuid.New()
		createdAt := time.Now().Unix()
		signature := "0xsig"

		handler := func(w http.ResponseWriter, r *http.Request) {
			expectedPath := "/channels/" + channelID.String() + "/operations/" + operationID.String()
			assert.Equal(t, expectedPath, r.URL.Path)
			assert.Equal(t, "GET", r.Method)
			assert.Equal(t, "Apikey test-api-key", r.Header.Get("Authorization"))

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			response := apiClient.Operation{
				OperationId:       operationID,
				Status:            apiClient.OperationStatusAccepted,
				ChainSelector:     "1337",
				Address:           "0x1234",
				WalletOperationId: "op-123",
				Transactions: []apiClient.Transaction{
					{To: "0x5678", Value: "0", Data: "0xabcd"},
				},
				Signature: &signature,
				CreatedAt: createdAt,
			}
			assert.NoError(t, json.NewEncoder(w).Encode(response))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		operation, err := client.GetOperation(context.Background(), channelID, operationID)

		require.NoError(t, err)
		assert.NotNil(t, operation)
		assert.Equal(t, operationID, operation.OperationId)
		assert.Equal(t, apiClient.OperationStatusAccepted, operation.Status)
		assert.Equal(t, "1337", operation.ChainSelector)
		assert.Equal(t, "0x1234", operation.Address)
	})

	t.Run("NotFound", func(t *testing.T) {
		channelID := uuid.New()
		operationID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{
				"message": "operation with ID " + operationID.String() + " not found",
				"type":    "NOT_FOUND",
				"code":    "OPERATION_NOT_FOUND",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		operation, err := client.GetOperation(context.Background(), channelID, operationID)

		require.Error(t, err)
		assert.Nil(t, operation)
		assert.ErrorIs(t, err, ErrOperationNotFound, "Expected ErrOperationNotFound, got: %v", err)
	})

	t.Run("ChannelNotFound", func(t *testing.T) {
		channelID := uuid.New()
		operationID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{
				"message": "channel with ID " + channelID.String() + " not found",
				"type":    "NOT_FOUND",
				"code":    "CHANNEL_NOT_FOUND",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		operation, err := client.GetOperation(context.Background(), channelID, operationID)

		require.Error(t, err)
		assert.Nil(t, operation)
		assert.ErrorIs(t, err, ErrChannelNotFound, "Expected ErrChannelNotFound, got: %v", err)
	})

	t.Run("ServerError", func(t *testing.T) {
		channelID := uuid.New()
		operationID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{
				"error": "Internal server error",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		operation, err := client.GetOperation(context.Background(), channelID, operationID)

		require.Error(t, err)
		assert.Nil(t, operation)
		require.ErrorIs(t, err, ErrGetOperation, "Expected ErrGetOperation, got: %v", err)
		assert.ErrorIs(t, err, apierror.ErrUnexpectedStatusCode, "Expected apierror.ErrUnexpectedStatusCode, got: %v", err)
	})
}

func TestClient_ListOperations(t *testing.T) {
	t.Run("Success", func(t *testing.T) {
		channelID := uuid.New()
		operation1ID := uuid.New()
		operation2ID := uuid.New()
		createdAt := time.Now().Unix()
		signature := "0xsig"
		signature2 := "0xsig2"

		handler := func(w http.ResponseWriter, r *http.Request) {
			expectedPath := "/channels/" + channelID.String() + "/operations"
			assert.Equal(t, expectedPath, r.URL.Path)
			assert.Equal(t, "GET", r.Method)
			assert.Equal(t, "Apikey test-api-key", r.Header.Get("Authorization"))

			// Check query parameters
			query := r.URL.Query()
			assert.Equal(t, "20", query.Get("limit"))
			assert.Equal(t, "0", query.Get("offset"))

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			response := apiClient.OperationList{
				Data: []apiClient.Operation{
					{
						OperationId:       operation1ID,
						Status:            apiClient.OperationStatusAccepted,
						ChainSelector:     "1337",
						Address:           "0x1234",
						WalletOperationId: "op-1",
						Transactions:      []apiClient.Transaction{{To: "0x5678", Value: "0", Data: "0xabcd"}},
						Signature:         &signature,
						CreatedAt:         createdAt,
					},
					{
						OperationId:       operation2ID,
						Status:            apiClient.OperationStatusConfirmed,
						ChainSelector:     "1337",
						Address:           "0x1234",
						WalletOperationId: "op-2",
						Transactions:      []apiClient.Transaction{{To: "0x5678", Value: "0", Data: "0xabcd"}},
						Signature:         &signature2,
						CreatedAt:         createdAt,
					},
				},
				HasMore: false,
			}
			assert.NoError(t, json.NewEncoder(w).Encode(response))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		limit := 20
		offset := int64(0)
		operations, hasMore, err := client.ListOperations(context.Background(), ListOperationsInput{
			ChannelID: channelID,
			Limit:     &limit,
			Offset:    &offset,
		})

		require.NoError(t, err)
		assert.Len(t, operations, 2)
		assert.False(t, hasMore)
		assert.Equal(t, operation1ID, operations[0].OperationId)
		assert.Equal(t, apiClient.OperationStatusAccepted, operations[0].Status)
		assert.Equal(t, operation2ID, operations[1].OperationId)
		assert.Equal(t, apiClient.OperationStatusConfirmed, operations[1].Status)
	})

	t.Run("WithFilters", func(t *testing.T) {
		channelID := uuid.New()
		operationID := uuid.New()
		createdAt := time.Now().Unix()
		status := apiClient.OperationStatusAccepted
		chainSelector := "1337"
		address := "0x1234"
		signature := "0xsig"
		handler := func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "GET", r.Method)

			// Check query parameters
			query := r.URL.Query()
			assert.Equal(t, string(status), query.Get("status"))
			assert.Equal(t, "1337", query.Get("chain_selector"))
			assert.Equal(t, address, query.Get("address"))

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			response := apiClient.OperationList{
				Data: []apiClient.Operation{
					{
						OperationId:       operationID,
						Status:            status,
						ChainSelector:     "1337",
						Address:           address,
						WalletOperationId: "op-1",
						Transactions:      []apiClient.Transaction{{To: "0x5678", Value: "0", Data: "0xabcd"}},
						Signature:         &signature,
						CreatedAt:         createdAt,
					},
				},
				HasMore: false,
			}
			assert.NoError(t, json.NewEncoder(w).Encode(response))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		statusFilter := []apiClient.OperationStatus{apiClient.OperationStatusAccepted}

		operations, hasMore, err := client.ListOperations(context.Background(), ListOperationsInput{
			ChannelID:     channelID,
			Status:        &statusFilter,
			ChainSelector: &chainSelector,
			Address:       &address,
		})

		require.NoError(t, err)
		assert.Len(t, operations, 1)
		assert.False(t, hasMore)
		assert.Equal(t, apiClient.OperationStatusAccepted, operations[0].Status)
		assert.Equal(t, "1337", operations[0].ChainSelector)
		assert.Equal(t, address, operations[0].Address)
	})

	t.Run("WithWalletIDFilter", func(t *testing.T) {
		channelID := uuid.New()
		operationID := uuid.New()
		walletID := uuid.New()
		createdAt := time.Now().Unix()
		status := apiClient.OperationStatusAccepted
		address := "0x1234"
		signature := "0xsig"
		handler := func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "GET", r.Method)

			// Check that wallet_id query parameter is passed correctly
			query := r.URL.Query()
			assert.Equal(t, walletID.String(), query.Get("wallet_id"))

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			response := apiClient.OperationList{
				Data: []apiClient.Operation{
					{
						OperationId:       operationID,
						Status:            status,
						ChainSelector:     "1337",
						Address:           address,
						WalletOperationId: "op-1",
						Transactions:      []apiClient.Transaction{{To: "0x5678", Value: "0", Data: "0xabcd"}},
						Signature:         &signature,
						CreatedAt:         createdAt,
					},
				},
				HasMore: false,
			}
			assert.NoError(t, json.NewEncoder(w).Encode(response))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		operations, hasMore, err := client.ListOperations(context.Background(), ListOperationsInput{
			ChannelID: channelID,
			WalletID:  &walletID,
		})

		require.NoError(t, err)
		assert.Len(t, operations, 1)
		assert.False(t, hasMore)
		assert.Equal(t, operationID, operations[0].OperationId)
	})

	t.Run("WithPagination", func(t *testing.T) {
		channelID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			query := r.URL.Query()
			assert.Equal(t, "10", query.Get("limit"))
			assert.Equal(t, "5", query.Get("offset"))

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			response := apiClient.OperationList{
				Data:    []apiClient.Operation{},
				HasMore: true,
			}
			assert.NoError(t, json.NewEncoder(w).Encode(response))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		limit := 10
		offset := int64(5)
		operations, hasMore, err := client.ListOperations(context.Background(), ListOperationsInput{
			ChannelID: channelID,
			Limit:     &limit,
			Offset:    &offset,
		})

		require.NoError(t, err)
		assert.Empty(t, operations)
		assert.True(t, hasMore)
	})

	t.Run("EmptyChannelID", func(t *testing.T) {
		handler := func(w http.ResponseWriter, r *http.Request) {
			t.Fatal("Should not make request with empty channel ID")
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		operations, hasMore, err := client.ListOperations(context.Background(), ListOperationsInput{
			ChannelID: uuid.Nil,
		})

		require.Error(t, err)
		assert.Nil(t, operations)
		assert.False(t, hasMore)
		assert.ErrorIs(t, err, ErrChannelIDRequired, "Expected ErrChannelIDRequired, got: %v", err)
	})

	t.Run("ChannelNotFound", func(t *testing.T) {
		channelID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{
				"message": "channel with ID " + channelID.String() + " not found",
				"type":    "NOT_FOUND",
				"code":    "CHANNEL_NOT_FOUND",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		operations, hasMore, err := client.ListOperations(context.Background(), ListOperationsInput{
			ChannelID: channelID,
		})

		require.Error(t, err)
		assert.Nil(t, operations)
		assert.False(t, hasMore)
		assert.ErrorIs(t, err, ErrChannelNotFound, "Expected ErrChannelNotFound, got: %v", err)
	})

	t.Run("ServerError", func(t *testing.T) {
		channelID := uuid.New()

		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			assert.NoError(t, json.NewEncoder(w).Encode(map[string]string{
				"error": "Internal server error",
			}))
		}

		client, server := setupTestClient(t, handler)
		defer server.Close()

		operations, hasMore, err := client.ListOperations(context.Background(), ListOperationsInput{
			ChannelID: channelID,
		})

		require.Error(t, err)
		assert.Nil(t, operations)
		assert.False(t, hasMore)
		require.ErrorIs(t, err, ErrListOperations, "Expected ErrListOperations, got: %v", err)
		assert.ErrorIs(t, err, apierror.ErrUnexpectedStatusCode, "Expected apierror.ErrUnexpectedStatusCode, got: %v", err)
	})
}
