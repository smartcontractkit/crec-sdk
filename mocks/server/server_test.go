package server

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	apiClient "github.com/smartcontractkit/crec-api-go/client"
)

func TestMockServer_Health_Events_Listeners_Wallets(t *testing.T) {
	s := NewMockServer()
	defer s.Close()

	// Health via raw HTTP
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.TestServer.URL+"/health-check", nil)
	if err != nil {
		t.Fatalf("build health-check request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("health-check request: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health-check status: %d", resp.StatusCode)
	}

	// Use the generated CREC client against the mock server
	c, err := apiClient.NewClientWithResponses(
		s.TestServer.URL,
		apiClient.WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			req.Header.Set("Authorization", "Apikey test-key")
			return nil
		}),
	)
	if err != nil {
		t.Fatalf("NewClientWithResponses: %v", err)
	}

	_ = uuid.New() // Keep uuid import for future use

	// Wallets: create, list, get by id
	testWalletName := "Test Wallet"
	walletCfg := apiClient.WalletConfiguration{"allowed_signers": []string{}}
	wallet, err := c.CreateWalletWithResponse(
		context.Background(), apiClient.CreateWallet{
			WalletOwnerAddress: "0xf39Fd6e51aad88F6F4ce6aB8827279cffFb92266",
			ChainSelector:      "1337",
			Name:               testWalletName,
			WalletType:         apiClient.WalletTypeECDSA,
			Configuration:      &walletCfg,
		},
	)
	if err != nil {
		t.Fatalf("PostWallets: %v", err)
	}
	if wallet.StatusCode() != http.StatusCreated || wallet.JSON201 == nil {
		t.Fatalf("unexpected wallet creation response")
	}
	list, err := c.ListWalletsWithResponse(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetWallets: %v", err)
	}
	if list.StatusCode() != http.StatusOK || list.JSON200 == nil {
		t.Fatalf("unexpected wallets list response")
	}
	one, err := c.GetWalletWithResponse(context.Background(), wallet.JSON201.WalletId)
	if err != nil {
		t.Fatalf("GetWalletsWalletId: %v", err)
	}
	if one.StatusCode() != http.StatusOK || one.JSON200 == nil {
		t.Fatalf("unexpected wallet get response")
	}

	// Test updating wallet name
	updatedName := "Updated Wallet Name"
	var updateRequest apiClient.PatchWallet
	if err := updateRequest.FromUpdateWallet(apiClient.UpdateWallet{Name: &updatedName}); err != nil {
		t.Fatalf("FromUpdateWallet: %v", err)
	}
	updateResp, err := c.UpdateWalletWithResponse(context.Background(), wallet.JSON201.WalletId, updateRequest)
	if err != nil {
		t.Fatalf("PatchWalletsWalletId: %v", err)
	}
	if updateResp.StatusCode() != http.StatusOK || updateResp.JSON200 == nil {
		t.Fatalf("unexpected wallet update response")
	}
	if updateResp.JSON200.Name != "Updated Wallet Name" {
		t.Fatalf("wallet name not updated correctly")
	}
}
