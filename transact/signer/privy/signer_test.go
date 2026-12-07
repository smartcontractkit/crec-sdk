package privy

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const mockSignature = "0x1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2c3d4e56"

func MockPrivyServer(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/wallets/mock-wallet-id-123", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		username, password, ok := r.BasicAuth()
		if !ok || username != "test-app-id" || password != "test-app-secret" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		appID := r.Header.Get("privy-app-id")
		if appID != "test-app-id" {
			http.Error(w, "Missing or invalid privy-app-id header", http.StatusBadRequest)
			return
		}

		wallet := WalletResponse{
			ID:           "mock-wallet-id-123",
			Address:      "0x742d35Cc6634C0532925a3b8D100d3F01F14bFE4",
			ChainType:    "ethereum",
			WalletIndex:  0,
			PublicKey:    "0x04c6047f9441ed7d6d3045406e95c07cd85c778e4b8cef3ca7abac09b95c709ee5ae0c2c2e9f1c6f3b8a6b6e7c8c9a8f7e9c8b6d3e5b7c9d8a6f7e9c8b6d5c7e8f9",
			WalletClient: "privy",
			Imported:     false,
		}

		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(wallet))
	})

	mux.HandleFunc("/v1/wallets/mock-wallet-id-123/rpc", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		username, password, ok := r.BasicAuth()
		if !ok || username != "test-app-id" || password != "test-app-secret" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		appID := r.Header.Get("privy-app-id")
		if appID != "test-app-id" {
			http.Error(w, "Missing or invalid privy-app-id header", http.StatusBadRequest)
			return
		}

		var rpcReq RPCRequest
		if err := json.NewDecoder(r.Body).Decode(&rpcReq); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		if rpcReq.Method != "secp256k1_sign" {
			http.Error(w, "Unsupported method", http.StatusBadRequest)
			return
		}

		rpcResp := RPCResponse{
			Method: "secp256k1_sign",
			Data: struct {
				Signature string `json:"signature"`
				Encoding  string `json:"encoding"`
			}{
				Signature: mockSignature,
				Encoding:  "hex",
			},
		}

		w.Header().Set("Content-Type", "application/json")
		assert.NoError(t, json.NewEncoder(w).Encode(rpcResp))
	})

	return httptest.NewServer(mux)
}

func TestNewSigner(t *testing.T) {
	tests := []struct {
		name        string
		appID       string
		appSecret   string
		walletID    string
		opts        []Option
		expectError bool
		wantErr     error
	}{
		{
			name:        "valid parameters",
			appID:       "test-app-id",
			appSecret:   "test-app-secret",
			walletID:    "test-wallet-id",
			expectError: false,
		},
		{
			name:        "valid parameters with custom base URL",
			appID:       "test-app-id",
			appSecret:   "test-app-secret",
			walletID:    "test-wallet-id",
			opts:        []Option{WithBaseURL("https://custom.api.privy.io")},
			expectError: false,
		},
		{
			name:        "empty app ID",
			appID:       "",
			appSecret:   "test-app-secret",
			walletID:    "test-wallet-id",
			expectError: true,
			wantErr:     ErrAppIDRequired,
		},
		{
			name:        "empty app secret",
			appID:       "test-app-id",
			appSecret:   "",
			walletID:    "test-wallet-id",
			expectError: true,
			wantErr:     ErrAppSecretRequired,
		},
		{
			name:        "empty wallet ID",
			appID:       "test-app-id",
			appSecret:   "test-app-secret",
			walletID:    "",
			expectError: true,
			wantErr:     ErrWalletIDRequired,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			signer, err := NewSigner(tt.appID, tt.appSecret, tt.walletID, tt.opts...)

			if tt.expectError {
				require.Error(t, err)
				require.Nil(t, signer)
				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
				}
			} else {
				require.NoError(t, err)
				require.NotNil(t, signer)
				require.Equal(t, tt.appID, signer.appID)
				require.Equal(t, tt.appSecret, signer.appSecret)
				require.Equal(t, tt.walletID, signer.walletID)
			}
		})
	}
}

func TestNewSigner_DefaultBaseURL(t *testing.T) {
	signer, err := NewSigner("test-app-id", "test-app-secret", "test-wallet-id")
	require.NoError(t, err)
	require.Equal(t, DefaultBaseURL, signer.baseURL)
}

func TestNewSigner_WithOptions(t *testing.T) {
	server := MockPrivyServer(t)
	defer server.Close()

	signer, err := NewSigner(
		"test-app-id",
		"test-app-secret",
		"mock-wallet-id-123",
		WithBaseURL(server.URL),
		WithHTTPClient(&http.Client{}),
	)
	require.NoError(t, err)
	require.NotNil(t, signer)
	require.Equal(t, server.URL, signer.baseURL)
}

func TestNewSignerFromEnv(t *testing.T) {
	tests := []struct {
		name        string
		envVars     map[string]string
		expectError bool
		wantErr     error
	}{
		{
			name: "valid environment variables",
			envVars: map[string]string{
				"PRIVY_APP_ID":     "test-app-id",
				"PRIVY_APP_SECRET": "test-app-secret",
				"PRIVY_WALLET_ID":  "test-wallet-id",
				"PRIVY_BASE_URL":   "https://api.privy.io",
			},
			expectError: false,
		},
		{
			name: "default base URL when not set",
			envVars: map[string]string{
				"PRIVY_APP_ID":     "test-app-id",
				"PRIVY_APP_SECRET": "test-app-secret",
				"PRIVY_WALLET_ID":  "test-wallet-id",
			},
			expectError: false,
		},
		{
			name: "missing app ID",
			envVars: map[string]string{
				"PRIVY_APP_SECRET": "test-app-secret",
				"PRIVY_WALLET_ID":  "test-wallet-id",
			},
			expectError: true,
			wantErr:     ErrEnvPrivyAppIDNotSet,
		},
		{
			name: "missing app secret",
			envVars: map[string]string{
				"PRIVY_APP_ID":    "test-app-id",
				"PRIVY_WALLET_ID": "test-wallet-id",
			},
			expectError: true,
			wantErr:     ErrEnvPrivyAppSecretNotSet,
		},
		{
			name: "missing wallet ID",
			envVars: map[string]string{
				"PRIVY_APP_ID":     "test-app-id",
				"PRIVY_APP_SECRET": "test-app-secret",
			},
			expectError: true,
			wantErr:     ErrEnvPrivyWalletIDNotSet,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Clear existing environment variables
			require.NoError(t, os.Unsetenv("PRIVY_APP_ID"))
			require.NoError(t, os.Unsetenv("PRIVY_APP_SECRET"))
			require.NoError(t, os.Unsetenv("PRIVY_WALLET_ID"))
			require.NoError(t, os.Unsetenv("PRIVY_BASE_URL"))

			// Set test environment variables
			for k, v := range tt.envVars {
				require.NoError(t, os.Setenv(k, v))
			}

			signer, err := NewSignerFromEnv()

			if tt.expectError {
				require.Error(t, err)
				require.Nil(t, signer)
				if tt.wantErr != nil {
					require.ErrorIs(t, err, tt.wantErr)
				}
			} else {
				require.NoError(t, err)
				require.NotNil(t, signer)
				require.Equal(t, tt.envVars["PRIVY_APP_ID"], signer.appID)
				require.Equal(t, tt.envVars["PRIVY_APP_SECRET"], signer.appSecret)
				require.Equal(t, tt.envVars["PRIVY_WALLET_ID"], signer.walletID)

				expectedBaseURL := tt.envVars["PRIVY_BASE_URL"]
				if expectedBaseURL == "" {
					expectedBaseURL = DefaultBaseURL
				}
				require.Equal(t, expectedBaseURL, signer.baseURL)
			}

			// Clean up environment variables
			for k := range tt.envVars {
				require.NoError(t, os.Unsetenv(k))
			}
		})
	}
}

func TestSigner_Sign(t *testing.T) {
	server := MockPrivyServer(t)
	defer server.Close()

	signer, err := NewSigner(
		"test-app-id",
		"test-app-secret",
		"mock-wallet-id-123",
		WithBaseURL(server.URL),
	)
	require.NoError(t, err)

	ctx := context.Background()
	hash := crypto.Keccak256([]byte("hello world"))

	signature, err := signer.Sign(ctx, hash)

	require.NoError(t, err)
	require.NotNil(t, signature)
	require.Equal(t, mockSignature, "0x"+hex.EncodeToString(signature))
}

func TestSigner_GetWalletAddress(t *testing.T) {
	server := MockPrivyServer(t)
	defer server.Close()

	signer, err := NewSigner(
		"test-app-id",
		"test-app-secret",
		"mock-wallet-id-123",
		WithBaseURL(server.URL),
	)
	require.NoError(t, err)

	ctx := context.Background()
	address, err := signer.GetWalletAddress(ctx)

	require.NoError(t, err)
	require.Equal(t, "0x742d35Cc6634C0532925a3b8D100d3F01F14bFE4", address)
}

func TestSigner_AuthenticationFailure(t *testing.T) {
	server := MockPrivyServer(t)
	defer server.Close()

	// Create signer with wrong credentials
	signer, err := NewSigner(
		"wrong-app-id",
		"wrong-app-secret",
		"mock-wallet-id-123",
		WithBaseURL(server.URL),
	)
	require.NoError(t, err)

	ctx := context.Background()

	hash := crypto.Keccak256([]byte("hello world"))
	_, err = signer.Sign(ctx, hash)
	require.Error(t, err)
	require.ErrorIs(t, err, ErrPrivyUnauthorized)

	_, err = signer.GetWalletAddress(ctx)
	require.Error(t, err)
	require.ErrorIs(t, err, ErrPrivyUnauthorized)
}

func TestSigner_ErrorHandling(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, err := w.Write([]byte(`{"error": "internal server error"}`))
		assert.NoError(t, err)
	}))
	defer server.Close()

	signer, err := NewSigner(
		"test-app-id",
		"test-app-secret",
		"test-wallet-id",
		WithBaseURL(server.URL),
	)
	require.NoError(t, err)

	ctx := context.Background()
	hash := crypto.Keccak256([]byte("hello world"))

	_, err = signer.Sign(ctx, hash)
	require.Error(t, err)
	require.ErrorIs(t, err, ErrPrivyRPCUnexpectedStatus)
}
