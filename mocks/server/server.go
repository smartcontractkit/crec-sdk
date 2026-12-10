package server

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/google/uuid"
	openapiTypes "github.com/oapi-codegen/runtime/types"

	"github.com/smartcontractkit/crec-api-go/stdserver"

	"github.com/smartcontractkit/crec-sdk/transact/adminop"
)

// MockServer is an in-memory HTTP server that implements the CREC API for testing.
// It provides channels, queries, watchers, wallets, and operations endpoints with no persistence.
type MockServer struct {
	TestServer *httptest.Server

	// mu protects concurrent access to the in-memory stores
	mu sync.RWMutex

	// simple in-memory stores for the mock
	wallets      []stdserver.Wallet
	channels     []stdserver.Channel
	operations   []stdserver.Operation
	queries      []stdserver.Query
	watchers     []stdserver.Watcher
	typeVersions []stdserver.WalletTypeVersion
	upgrades     []stdserver.WalletUpgrade
	adminOps     []stdserver.WalletAdminOperation
}

var _ stdserver.ServerInterface = (*MockServer)(nil)

// NewMockServer creates and starts a new MockServer with an in-memory store.
// Call Close when done to shut down the HTTP server.
func NewMockServer() *MockServer {
	s := &MockServer{
		wallets:      make([]stdserver.Wallet, 0),
		channels:     make([]stdserver.Channel, 0),
		operations:   make([]stdserver.Operation, 0),
		queries:      make([]stdserver.Query, 0),
		watchers:     make([]stdserver.Watcher, 0),
		typeVersions: defaultWalletTypeCatalog(),
		upgrades:     make([]stdserver.WalletUpgrade, 0),
		adminOps:     make([]stdserver.WalletAdminOperation, 0),
	}
	r := http.NewServeMux()
	h := stdserver.HandlerFromMux(s, r)

	s.TestServer = httptest.NewServer(h)
	return s
}

// Close shuts down the mock HTTP server and releases resources.
func (s *MockServer) Close() {
	if s.TestServer != nil {
		s.TestServer.Close()
	}
}

// GetHealthCheck handles GET /health and returns a healthy status.
func (s *MockServer) GetHealthCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(
		stdserver.HealthCheck{
			Status: "ok",
		},
	)
}

// ListNetworks handles GET /networks and returns an empty network list.
func (s *MockServer) ListNetworks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.NetworkList{
		Data:    []stdserver.Network{},
		HasMore: false,
	})
}

// ============================================================================
// CHANNELS ENDPOINTS
// ============================================================================

func (s *MockServer) CreateChannel(w http.ResponseWriter, r *http.Request) {
	var request stdserver.CreateChannel
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	channelID := uuid.New()
	now := time.Now().Unix()
	channel := stdserver.Channel{
		ChannelId: channelID,
		Name:      request.Name,
		CreatedAt: now,
		Status:    stdserver.ChannelStatusActive,
	}

	s.mu.Lock()
	s.channels = append(s.channels, channel)
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(channel)
}

func (s *MockServer) ListChannels(w http.ResponseWriter, r *http.Request, params stdserver.ListChannelsParams) {
	limit := 20
	offset := 0
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}
	if params.Offset != nil && *params.Offset >= 0 {
		offset = int(*params.Offset)
	}

	s.mu.RLock()
	channels := make([]stdserver.Channel, len(s.channels))
	copy(channels, s.channels)
	s.mu.RUnlock()

	filteredChannels := channels
	if params.Name != nil && *params.Name != "" {
		filtered := []stdserver.Channel{}
		for _, ch := range channels {
			if ch.Name == *params.Name {
				filtered = append(filtered, ch)
			}
		}
		filteredChannels = filtered
	}
	if params.Status != nil {
		filtered := []stdserver.Channel{}
		for _, ch := range filteredChannels {
			for _, st := range *params.Status {
				if ch.Status == st {
					filtered = append(filtered, ch)
					break
				}
			}
		}
		filteredChannels = filtered
	}

	end := offset + limit
	if end > len(filteredChannels) {
		end = len(filteredChannels)
	}
	data := []stdserver.Channel{}
	if offset < len(filteredChannels) {
		data = filteredChannels[offset:end]
	}
	hasMore := end < len(filteredChannels)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.ChannelList{Data: data, HasMore: hasMore})
}

func (s *MockServer) GetChannel(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, ch := range s.channels {
		if ch.ChannelId == channelID {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(ch)
			return
		}
	}
	http.Error(w, "channel not found", http.StatusNotFound)
}

func (s *MockServer) UpdateChannel(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID) {
	var request stdserver.PatchChannel
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Find and update the channel
	for i, ch := range s.channels {
		if ch.ChannelId == channelID {
			if request.Name != nil {
				s.channels[i].Name = *request.Name
			}
			if request.Description != nil {
				s.channels[i].Description = request.Description
			}
			if request.Status != nil {
				s.channels[i].Status = *request.Status
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(s.channels[i])
			return
		}
	}
	http.Error(w, "channel not found", http.StatusNotFound)
}

// ============================================================================
// OPERATIONS ENDPOINTS (under channels)
// ============================================================================

func (s *MockServer) CreateOperation(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID) {
	var request stdserver.CreateOperation
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	operationID := uuid.New()
	now := time.Now().Unix()

	txs := make([]stdserver.Transaction, 0, len(request.Transactions))
	for _, tx := range request.Transactions {
		txs = append(txs, stdserver.Transaction{
			To:    tx.To,
			Value: tx.Value,
			Data:  tx.Data,
		})
	}

	operation := stdserver.Operation{
		OperationId:       operationID,
		Status:            stdserver.OperationStatusAccepted,
		ChainSelector:     request.ChainSelector,
		Address:           request.Address,
		WalletOperationId: request.WalletOperationId,
		Deadline:          request.Deadline,
		Transactions:      txs,
		Signature:         request.Signature,
		CreatedAt:         now,
	}

	// Store the operation so it can be retrieved later
	s.mu.Lock()
	s.operations = append(s.operations, operation)
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(stdserver.OperationResponse{
		OperationId: operationID,
	})
}

func (s *MockServer) ListOperations(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, params stdserver.ListOperationsParams) {
	limit := 20
	offset := 0
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}
	if params.Offset != nil && *params.Offset >= 0 {
		offset = int(*params.Offset)
	}

	s.mu.RLock()
	operations := make([]stdserver.Operation, len(s.operations))
	copy(operations, s.operations)
	s.mu.RUnlock()

	// Filter operations by optional query params
	// Note: Operations don't have a ChannelId field in the schema, so we return all operations
	filteredOps := []stdserver.Operation{}
	for _, op := range operations {
		// Filter by status if provided
		if params.Status != nil {
			found := false
			for _, st := range *params.Status {
				if op.Status == st {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}

		// Filter by chainSelector if provided
		if params.ChainSelector != nil {
			if op.ChainSelector != *params.ChainSelector {
				continue
			}
		}

		// Filter by address if provided
		if params.Address != nil && op.Address != *params.Address {
			continue
		}

		filteredOps = append(filteredOps, op)
	}

	end := offset + limit
	if end > len(filteredOps) {
		end = len(filteredOps)
	}
	data := []stdserver.Operation{}
	if offset < len(filteredOps) {
		data = filteredOps[offset:end]
	}
	hasMore := end < len(filteredOps)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.OperationList{Data: data, HasMore: hasMore})
}

func (s *MockServer) GetOperation(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, operationID openapiTypes.UUID) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, op := range s.operations {
		if op.OperationId == operationID {
			// Note: Operations don't have a ChannelId field in the schema
			// This is a simplified mock that returns the operation if it exists, regardless of channel
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(op)
			return
		}
	}
	http.Error(w, "operation not found", http.StatusNotFound)
}

func (s *MockServer) FinalizeOrCancelOperation(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, operationID openapiTypes.UUID) {
	var request stdserver.PatchOperation
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i, op := range s.operations {
		if op.OperationId != operationID {
			continue
		}

		now := time.Now().Unix()

		if finalize, err := request.AsFinalizeOperation(); err == nil {
			s.operations[i].Status = stdserver.OperationStatusAccepted
			s.operations[i].Signature = &finalize.Signature
			s.operations[i].Digest = &finalize.Digest
			s.operations[i].SignedAt = &now
		} else if cancel, err := request.AsCancelOperation(); err == nil {
			_ = cancel
			s.operations[i].Status = stdserver.OperationStatusCancelled
			s.operations[i].CancelledAt = &now
		} else {
			http.Error(w, "invalid patch operation", http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(s.operations[i])
		return
	}

	http.Error(w, "operation not found", http.StatusNotFound)
}

// ============================================================================
// QUERIES ENDPOINTS (under channels)
// ============================================================================

func (s *MockServer) CreateQuery(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID) {
	var request stdserver.CreateQuery
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	queryID := uuid.New()
	now := time.Now().Unix()
	query := stdserver.Query{
		QueryId:       queryID,
		ChannelId:     channelID,
		Status:        stdserver.QueryStatusAccepted,
		QueryKind:     request.QueryKind,
		ChainSelector: request.ChainSelector,
		CreatedAt:     now,
		UpdatedAt:     now,
		Target:        deriveQueryTarget(request),
	}

	s.mu.Lock()
	s.queries = append(s.queries, query)
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(stdserver.QueryAcceptedResponse{
		QueryId: queryID,
		Status:  stdserver.QueryStatusAccepted,
	})
}

func (s *MockServer) ListQueries(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, params stdserver.ListQueriesParams) {
	limit := 20
	offset := 0
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}
	if params.Offset != nil && *params.Offset >= 0 {
		offset = int(*params.Offset)
	}

	s.mu.RLock()
	queries := make([]stdserver.Query, len(s.queries))
	copy(queries, s.queries)
	s.mu.RUnlock()

	filtered := []stdserver.Query{}
	for _, query := range queries {
		if query.ChannelId != channelID {
			continue
		}
		if params.Status != nil {
			matched := false
			for _, status := range *params.Status {
				if query.Status == status {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		filtered = append(filtered, query)
	}

	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}

	data := []stdserver.Query{}
	if offset < len(filtered) {
		data = append(data, filtered[offset:end]...)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.QueryList{
		Data:    data,
		HasMore: end < len(filtered),
	})
}

func (s *MockServer) GetQuery(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, queryID openapiTypes.UUID) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, query := range s.queries {
		if query.ChannelId == channelID && query.QueryId == queryID {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(query)
			return
		}
	}
	http.Error(w, "query not found", http.StatusNotFound)
}

// deriveQueryTarget returns the server-side display target for a chain query,
// selected from the inner read type by query kind. Mirrors the real API
// contract: evm_call uses the contract address; new kinds add new cases here.
func deriveQueryTarget(request stdserver.CreateQuery) string {
	switch request.QueryKind {
	case stdserver.QueryKindEVMCall:
		return request.Params.ContractAddress
	default:
		return ""
	}
}

// ============================================================================
// EVENTS ENDPOINTS
// ============================================================================

func (s *MockServer) ListChannelEvents(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, params stdserver.ListChannelEventsParams) {
	// Not implemented - events service
	w.WriteHeader(http.StatusNotImplemented)
}

func (s *MockServer) SearchChannelEvents(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, params stdserver.SearchChannelEventsParams) {
	// Not implemented - events service
	w.WriteHeader(http.StatusNotImplemented)
}

func (s *MockServer) GetChannelEvent(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, eventID openapiTypes.UUID) {
	// Not implemented - events service
	w.WriteHeader(http.StatusNotImplemented)
}

// ============================================================================
// WATCHERS ENDPOINTS (under channels)
// ============================================================================

func (s *MockServer) ListWatchers(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, params stdserver.ListWatchersParams) {
	limit := 20
	offset := 0
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}
	if params.Offset != nil && *params.Offset >= 0 {
		offset = int(*params.Offset)
	}

	s.mu.RLock()
	watchers := make([]stdserver.Watcher, len(s.watchers))
	copy(watchers, s.watchers)
	s.mu.RUnlock()

	// Filter by channel ID and query parameters
	filteredWatchers := []stdserver.Watcher{}
	for _, watcher := range watchers {
		// First, filter by channelId - only return watchers from this channel
		if watcher.ChannelId != channelID {
			continue
		}

		// Apply optional query filters
		if params.Status != nil {
			found := false
			for _, st := range *params.Status {
				if watcher.Status == st {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if params.Address != nil && watcher.Address != *params.Address {
			continue
		}
		if params.Service != nil {
			if watcher.Service == nil {
				continue
			}
			found := false
			for _, svc := range *params.Service {
				if *watcher.Service == svc {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if params.Name != nil {
			if watcher.Name == nil || *watcher.Name != *params.Name {
				continue
			}
		}
		if params.ChainSelector != nil {
			if watcher.ChainSelector != *params.ChainSelector {
				continue
			}
		}
		if params.EventName != nil {
			// Check if the watcher monitors this event
			eventFound := false
			for _, event := range watcher.Events {
				if event == *params.EventName {
					eventFound = true
					break
				}
			}
			if !eventFound {
				continue
			}
		}

		filteredWatchers = append(filteredWatchers, watcher)
	}

	end := offset + limit
	if end > len(filteredWatchers) {
		end = len(filteredWatchers)
	}
	data := []stdserver.WatcherSummary{}
	if offset < len(filteredWatchers) {
		watchersSlice := filteredWatchers[offset:end]
		for _, watcher := range watchersSlice {
			summary := stdserver.WatcherSummary{
				WatcherId:     watcher.WatcherId,
				Name:          watcher.Name,
				ChainSelector: watcher.ChainSelector,
				Address:       watcher.Address,
				Status:        watcher.Status,
				ChannelId:     watcher.ChannelId,
				CreatedAt:     watcher.CreatedAt,
				DonFamily:     watcher.DonFamily,
			}
			data = append(data, summary)
		}
	}
	hasMore := end < len(filteredWatchers)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.WatcherList{Data: data, HasMore: hasMore})
}

func (s *MockServer) CreateWatcher(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID) {
	var request stdserver.CreateWatcher
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	watcherID := uuid.New()
	now := time.Now().Unix()

	// Create watcher based on the union type
	watcher := stdserver.Watcher{
		WatcherId: watcherID,
		ChannelId: channelID,
		Address:   "",
		Status:    stdserver.WatcherStatusPending, // Start as pending
		CreatedAt: now,
		Events:    []string{},
	}

	// Handle the union type - try to unmarshal as service first, then ABI
	if svcReq, err := request.AsCreateWatcherWithService(); err == nil {
		watcher.Name = &svcReq.Name
		serviceVal := svcReq.Service
		watcher.Service = &serviceVal
		watcher.Address = svcReq.Address
		watcher.ChainSelector = svcReq.ChainSelector
		watcher.Events = svcReq.Events
	} else if abiReq, err := request.AsCreateWatcherWithABI(); err == nil {
		watcher.Name = &abiReq.Name
		watcher.Address = abiReq.Address
		watcher.ChainSelector = abiReq.ChainSelector
		watcher.Events = abiReq.Events
		watcher.Abi = &abiReq.Abi
	} else {
		http.Error(w, "invalid watcher request", http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	s.watchers = append(s.watchers, watcher)
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(watcher)
}

func (s *MockServer) GetWatcher(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, watcherID openapiTypes.UUID) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, watcher := range s.watchers {
		if watcher.WatcherId == watcherID {
			// Validate that the watcher belongs to the requested channel
			if watcher.ChannelId != channelID {
				http.Error(w, "watcher not found", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(watcher)
			return
		}
	}
	http.Error(w, "watcher not found", http.StatusNotFound)
}

func (s *MockServer) UpdateWatcher(w http.ResponseWriter, r *http.Request, channelID openapiTypes.UUID, watcherID openapiTypes.UUID) {
	var request stdserver.UpdateWatcher
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i, watcher := range s.watchers {
		if watcher.WatcherId == watcherID {
			if watcher.ChannelId != channelID {
				http.Error(w, "watcher not found", http.StatusNotFound)
				return
			}

			if request.Name != nil {
				s.watchers[i].Name = request.Name
			}

			if request.Status != nil && *request.Status == stdserver.WatcherStatusArchived {
				s.watchers[i].Status = stdserver.WatcherStatusArchiving
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(s.watchers[i])

				scheduleWatcherArchive(
					watcherID,
					50*time.Millisecond,
					func(id uuid.UUID) bool {
						return s.archiveWatcher(id)
					},
				)
				return
			}

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(s.watchers[i])
			return
		}
	}
	http.Error(w, "watcher not found", http.StatusNotFound)
}

func (s *MockServer) CreateWallet(w http.ResponseWriter, r *http.Request) {
	var in stdserver.CreateWallet
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	id := uuid.New()
	now := time.Now().Unix()
	wallet := stdserver.Wallet{
		WalletId:      id,
		Address:       in.WalletOwnerAddress,
		ChainSelector: in.ChainSelector,
		Name:          in.Name,
		WalletType:    in.WalletType,
		CreatedAt:     &now,
		Status:        stdserver.WalletStatusDeployed,
	}
	if in.Configuration != nil {
		wallet.Configuration = *in.Configuration
	}
	if in.AllowedEcdsaSigners != nil {
		wallet.AllowedEcdsaSigners = *in.AllowedEcdsaSigners
	}
	if in.AllowedRsaSigners != nil {
		wallet.AllowedRsaSigners = *in.AllowedRsaSigners
	}
	// typeVersions is immutable after NewMockServer, so it is safe to read unlocked
	if version, ok := s.defaultVersion(wallet.WalletType, wallet.ChainSelector); ok {
		wallet.ImplementationVersion = &version
	}

	s.mu.Lock()
	s.wallets = append(s.wallets, wallet)
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(wallet)
}

func (s *MockServer) ListWallets(w http.ResponseWriter, r *http.Request, params stdserver.ListWalletsParams) {
	// simple pagination on our in-memory slice
	limit := 50
	offset := 0
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}
	if params.Offset != nil && *params.Offset >= 0 {
		offset = int(*params.Offset)
	}

	s.mu.RLock()
	wallets := make([]stdserver.Wallet, len(s.wallets))
	copy(wallets, s.wallets)
	s.mu.RUnlock()

	end := offset + limit
	if end > len(wallets) {
		end = len(wallets)
	}
	data := []stdserver.Wallet{}
	if offset < len(wallets) {
		data = wallets[offset:end]
	}
	hasMore := end < len(wallets)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.WalletList{Data: data, HasMore: hasMore})
}

func (s *MockServer) GetWallet(w http.ResponseWriter, r *http.Request, walletID openapiTypes.UUID) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, wallet := range s.wallets {
		if wallet.WalletId == walletID {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(wallet)
			return
		}
	}
	http.Error(w, "wallet not found", http.StatusNotFound)
}

// UpdateWallet serves PATCH /wallets/{id}: an UpgradeWallet body (status
// upgrading) submits an upgrade, any other body edits or archives the wallet.
func (s *MockServer) UpdateWallet(w http.ResponseWriter, r *http.Request, walletID openapiTypes.UUID) {
	var body stdserver.PatchWallet
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	raw, err := body.MarshalJSON()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var probe struct {
		Status string `json:"status"`
	}
	if err = json.Unmarshal(raw, &probe); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if probe.Status == string(stdserver.UpgradeWalletStatusUpgrading) {
		upgrade, asErr := body.AsUpgradeWallet()
		if asErr != nil {
			http.Error(w, asErr.Error(), http.StatusBadRequest)
			return
		}
		s.upgradeWallet(w, walletID, upgrade)
		return
	}
	request, err := body.AsUpdateWallet()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for i, wallet := range s.wallets {
		if wallet.WalletId == walletID {
			if request.Name != nil {
				s.wallets[i].Name = *request.Name
			}
			if request.Status != nil {
				s.wallets[i].Status = stdserver.WalletStatus(*request.Status)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(s.wallets[i])
			return
		}
	}
	http.Error(w, "wallet not found", http.StatusNotFound)
}

// ============================================================================
// WALLET TYPE VERSIONS ENDPOINTS
// ============================================================================

func (s *MockServer) ListWalletTypeVersions(w http.ResponseWriter, r *http.Request, walletType stdserver.WalletType, params stdserver.ListWalletTypeVersionsParams) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	versions := []stdserver.WalletTypeVersion{}
	for _, v := range s.typeVersions {
		if v.WalletType != walletType {
			continue
		}
		if params.Status != nil && v.Status != *params.Status {
			continue
		}
		if params.ChainSelector != nil {
			// Versions with no deployment on that chain are still returned
			deployments := []stdserver.WalletTypeVersionDeployment{}
			for _, d := range v.Deployments {
				if d.ChainSelector == *params.ChainSelector {
					deployments = append(deployments, d)
				}
			}
			v.Deployments = deployments
		}
		versions = append(versions, v)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.WalletTypeVersionList{Data: versions})
}

func (s *MockServer) GetWalletTypeVersion(w http.ResponseWriter, r *http.Request, walletType stdserver.WalletType, implementationVersion string) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, v := range s.typeVersions {
		if v.WalletType == walletType && v.ImplementationVersion == implementationVersion {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(v)
			return
		}
	}
	writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
		stdserver.ApplicationErrorCodeWalletTypeVersionNotFound,
		"no version "+implementationVersion+" published for wallet type "+string(walletType))
}

// ============================================================================
// WALLET UPGRADES ENDPOINTS (under wallets)
// ============================================================================

// writeApplicationError emits a coded tenant error body, the shape the API's
// classified errors carry.
func writeApplicationError(w http.ResponseWriter, status int, errType stdserver.ApplicationErrorType, code stdserver.ApplicationErrorCode, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(stdserver.ApplicationError{
		Type:    errType,
		Code:    &code,
		Message: message,
	})
}

// writeValidationError emits an uncoded validation error, the shape courier
// uses for submission-shape rejections that carry no machine-readable code.
func writeValidationError(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(stdserver.ApplicationError{
		Type:    stdserver.VALIDATIONERROR,
		Message: message,
	})
}

// writeConflictError emits an uncoded conflict error, the shape courier uses
// for the cross-kind in-flight rejections that carry no machine-readable code.
func writeConflictError(w http.ResponseWriter, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	_ = json.NewEncoder(w).Encode(stdserver.ApplicationError{
		Type:    stdserver.CONFLICT,
		Message: message,
	})
}

// findWalletIdx returns the index of the wallet in the store, or -1.
// Callers hold the lock.
func (s *MockServer) findWalletIdx(walletID openapiTypes.UUID) int {
	for i, wallet := range s.wallets {
		if wallet.WalletId == walletID {
			return i
		}
	}
	return -1
}

// hasPendingUpgrade reports whether the wallet has an upgrade in flight.
// Callers hold the lock.
func (s *MockServer) hasPendingUpgrade(walletID openapiTypes.UUID) bool {
	for _, up := range s.upgrades {
		if up.WalletId == walletID && up.Outcome == stdserver.WalletActionOutcomePending {
			return true
		}
	}
	return false
}

// hasPendingAdminOperation reports whether the wallet has an administrative
// operation in flight. Callers hold the lock.
func (s *MockServer) hasPendingAdminOperation(walletID openapiTypes.UUID) bool {
	for _, op := range s.adminOps {
		if op.WalletId == walletID && op.Outcome == stdserver.WalletActionOutcomePending {
			return true
		}
	}
	return false
}

// findTypeVersion returns the catalog row for (walletType, version), or nil.
func (s *MockServer) findTypeVersion(walletType stdserver.WalletType, version string) *stdserver.WalletTypeVersion {
	for i := range s.typeVersions {
		if s.typeVersions[i].WalletType == walletType && s.typeVersions[i].ImplementationVersion == version {
			return &s.typeVersions[i]
		}
	}
	return nil
}

// deploymentOn returns the version's deployment on the chain, or nil.
func deploymentOn(version *stdserver.WalletTypeVersion, chainSelector string) *stdserver.WalletTypeVersionDeployment {
	for i := range version.Deployments {
		if version.Deployments[i].ChainSelector == chainSelector {
			return &version.Deployments[i]
		}
	}
	return nil
}

// validateRelayShape mirrors courier's submission checks: the operation carries
// exactly one zero-value self-call on the wallet the path names, its deadline is
// the authorization's (non-zero), and the two wallet_operation_id namespaces
// differ. Chain and address come from the path, so the body cannot contradict them.
// Returns the rejection message, or "".
func validateRelayShape(wallet stdserver.Wallet, operation stdserver.SignedAdminOperation, auth stdserver.AdminAuthorization, kind string) string {
	switch {
	case len(operation.Transactions) != 1:
		return fmt.Sprintf("an %s operation carries exactly one transaction", kind)
	case !strings.EqualFold(operation.Transactions[0].To, wallet.Address):
		return "the operation's transaction must target the wallet the path names"
	case !isZeroValue(operation.Transactions[0].Value):
		return fmt.Sprintf("the %s transaction must carry no value", kind)
	case auth.Deadline <= 0:
		return "authorization deadline must be non-zero"
	case operation.Deadline != auth.Deadline:
		return "operation deadline must equal the authorization deadline"
	case operation.WalletOperationId == auth.WalletOperationId:
		return "authorization wallet_operation_id must differ from the operation's"
	case strings.TrimSpace(operation.Signature) == "":
		return fmt.Sprintf("an %s operation must be signed", kind)
	case strings.TrimSpace(auth.Signature) == "":
		return "authorization signature is required"
	}
	return ""
}

// isZeroValue mirrors courier: an empty value or any decimal string parsing to
// zero carries no value.
func isZeroValue(value string) bool {
	v, ok := new(big.Int).SetString(strings.TrimSpace(value), 10)
	return strings.TrimSpace(value) == "" || (ok && v.Sign() == 0)
}

// admitWalletUpgrade applies courier's admission rules under the lock and
// records the pending upgrade, or returns a reject that writes the error
// response once the lock is released.
//
// The mock repacks the expected calldata with the production adminop package,
// so it checks the SDK is self-consistent, not that adminop packs correctly,
// and it does not verify signatures. Independent coverage comes from
// TestPackUpgradeMatchesReferenceABI and the contract vectors in
// TestAdminAuthorizationContractVectors.
func (s *MockServer) admitWalletUpgrade(walletID openapiTypes.UUID, request stdserver.UpgradeWallet) (stdserver.WalletUpgrade, stdserver.Wallet, func(http.ResponseWriter)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	walletIdx := s.findWalletIdx(walletID)
	if walletIdx == -1 {
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
				stdserver.ApplicationErrorCodeWalletNotFound, "wallet not found")
		}
	}
	wallet := s.wallets[walletIdx]

	switch {
	case wallet.Status == stdserver.WalletStatusArchived:
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletAlreadyArchived, "wallet is archived")
		}
	case wallet.Status == stdserver.WalletStatusUpgrading || s.hasPendingUpgrade(walletID):
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletUpgradeInProgress, "an upgrade of the wallet is in flight")
		}
	case s.hasPendingAdminOperation(walletID):
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			// Courier rejects this with an uncoded 409: the code
			// WALLET_UPGRADE_IN_PROGRESS names only an upgrade in flight.
			writeConflictError(w, "an administrative operation of the wallet is in flight; wait for it to resolve before upgrading")
		}
	}

	if msg := validateRelayShape(wallet, request.Operation, request.Authorization, "upgrade"); msg != "" {
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeValidationError(w, msg)
		}
	}

	// The wallet's recorded version must be upgradeable through CREC.
	currentVersion := ""
	if wallet.ImplementationVersion != nil {
		currentVersion = *wallet.ImplementationVersion
	}
	current := s.findTypeVersion(wallet.WalletType, currentVersion)
	if current == nil || !current.IsUpgradeable {
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletNotUpgradeable,
				"the wallet's recorded version cannot be upgraded through CREC")
		}
	}

	// The target must be a published, active version of the wallet's type,
	// deployed on the wallet's network, different from the recorded one.
	target := s.findTypeVersion(wallet.WalletType, request.TargetVersion)
	if target == nil {
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
				stdserver.ApplicationErrorCodeWalletTypeVersionNotFound,
				"no version "+request.TargetVersion+" published for wallet type "+string(wallet.WalletType))
		}
	}
	if target.Status == stdserver.WalletTypeVersionStatusDeprecated {
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletTypeVersionDeprecated, "wallet type version is deprecated")
		}
	}
	deployment := deploymentOn(target, wallet.ChainSelector)
	if deployment == nil {
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletTypeVersionNotDeployed,
				"wallet type version is not deployed on the wallet's network")
		}
	}
	if request.TargetVersion == currentVersion {
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletUpgradeTargetAlreadyRecorded,
				"the wallet is already recorded on the target version")
		}
	}
	// The calldata must be the canonical upgradeToWithAuthorization call to
	// the catalog's implementation address, carrying the submitted
	// authorization, byte for byte.
	if msg := checkUpgradeCalldata(request, deployment.ImplementationAddress); msg != "" {
		return stdserver.WalletUpgrade{}, stdserver.Wallet{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusBadRequest, stdserver.VALIDATIONERROR,
				stdserver.ApplicationErrorCodeWalletUpgradePayloadMismatch, msg)
		}
	}

	now := time.Now().Unix()
	implAddress := deployment.ImplementationAddress
	authorizedKey := mockAuthorizedKey(s.wallets[walletIdx])
	upgrade := stdserver.WalletUpgrade{
		UpgradeId:             uuid.New(),
		WalletId:              walletID,
		FromVersion:           s.wallets[walletIdx].ImplementationVersion,
		ToVersion:             request.TargetVersion,
		ImplementationAddress: &implAddress,
		Outcome:               stdserver.WalletActionOutcomePending,
		Source:                stdserver.WalletVersionChangeSourceCRECUpgrade,
		AuthorizedKey:         &authorizedKey,
		RequestedBy:           mockSubject,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	s.upgrades = append(s.upgrades, upgrade)
	s.wallets[walletIdx].Status = stdserver.WalletStatusUpgrading
	return upgrade, s.wallets[walletIdx], nil
}

// upgradeWallet serves the upgrade branch of PATCH /wallets/{id}: 202 with the
// upgrading wallet and the upgrade_id to follow.
func (s *MockServer) upgradeWallet(w http.ResponseWriter, walletID openapiTypes.UUID, request stdserver.UpgradeWallet) {
	upgrade, wallet, reject := s.admitWalletUpgrade(walletID, request)
	if reject != nil {
		reject(w)
		return
	}

	// Mirror the real lifecycle: the upgrade settles asynchronously
	go func() {
		time.Sleep(50 * time.Millisecond)
		s.completeWalletUpgrade(upgrade.UpgradeId)
	}()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", fmt.Sprintf("/wallets/%s/upgrades/%s", walletID, upgrade.UpgradeId))
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(struct {
		stdserver.Wallet
		UpgradeID openapiTypes.UUID `json:"upgrade_id"`
	}{wallet, upgrade.UpgradeId})
}

// checkUpgradeCalldata re-packs the canonical upgradeToWithAuthorization call
// from the submission and compares it against the operation's transaction
// calldata, byte for byte. Returns the mismatch detail, or "".
func checkUpgradeCalldata(request stdserver.UpgradeWallet, implementationAddress string) string {
	opID, ok := new(big.Int).SetString(request.Authorization.WalletOperationId, 10)
	if !ok {
		return "authorization wallet_operation_id must be a decimal integer"
	}
	signature, err := hex.DecodeString(strings.TrimPrefix(strings.TrimPrefix(request.Authorization.Signature, "0x"), "0X"))
	if err != nil {
		return "authorization signature is not hex"
	}
	want, err := adminop.PackUpgradeToWithAuthorization(
		common.HexToAddress(implementationAddress),
		opID, big.NewInt(request.Authorization.Deadline), signature)
	if err != nil {
		return "failed to re-pack upgrade call: " + err.Error()
	}
	got, err := hex.DecodeString(strings.TrimPrefix(strings.TrimPrefix(request.Operation.Transactions[0].Data, "0x"), "0X"))
	if err != nil {
		return "transaction data is not hex"
	}
	if !bytes.Equal(want, got) {
		return "transaction is not a canonical upgradeToWithAuthorization call carrying the submitted authorization"
	}
	return ""
}

func (s *MockServer) ListWalletUpgrades(w http.ResponseWriter, r *http.Request, walletID openapiTypes.UUID, params stdserver.ListWalletUpgradesParams) {
	limit := 50
	offset := 0
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}
	if params.Offset != nil && *params.Offset >= 0 {
		offset = int(*params.Offset)
	}

	s.mu.RLock()
	if s.findWalletIdx(walletID) == -1 {
		s.mu.RUnlock()
		writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
			stdserver.ApplicationErrorCodeWalletNotFound, "wallet not found")
		return
	}
	upgrades := make([]stdserver.WalletUpgrade, len(s.upgrades))
	copy(upgrades, s.upgrades)
	s.mu.RUnlock()

	filtered := []stdserver.WalletUpgrade{}
	for _, up := range upgrades {
		if up.WalletId != walletID {
			continue
		}
		if params.Source != nil && up.Source != *params.Source {
			continue
		}
		if params.Outcome != nil && up.Outcome != *params.Outcome {
			continue
		}
		filtered = append(filtered, up)
	}

	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	data := []stdserver.WalletUpgrade{}
	if offset < len(filtered) {
		data = filtered[offset:end]
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.WalletUpgradeList{Data: data, HasMore: end < len(filtered)})
}

func (s *MockServer) GetWalletUpgrade(w http.ResponseWriter, r *http.Request, walletID openapiTypes.UUID, upgradeID openapiTypes.UUID) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.findWalletIdx(walletID) == -1 {
		writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
			stdserver.ApplicationErrorCodeWalletNotFound, "wallet not found")
		return
	}
	for _, up := range s.upgrades {
		if up.WalletId == walletID && up.UpgradeId == upgradeID {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(up)
			return
		}
	}
	writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
		stdserver.ApplicationErrorCodeWalletUpgradeNotFound, "wallet upgrade not found")
}

// ============================================================================
// WALLET ADMIN OPERATIONS ENDPOINTS (under wallets)
// ============================================================================

// admitWalletAdminOperation applies courier's admission rules under the lock
// and records the pending operation, or returns a reject that writes the
// error response once the lock is released.
//
// The mock repacks the expected calldata with the production adminop package,
// so it checks the SDK is self-consistent, not that adminop packs correctly,
// and it does not verify signatures. Independent coverage comes from
// TestPackUpgradeMatchesReferenceABI and the contract vectors in
// TestAdminAuthorizationContractVectors.
func (s *MockServer) admitWalletAdminOperation(walletID openapiTypes.UUID, request stdserver.CreateWalletAdminOperation) (stdserver.WalletAdminOperation, func(http.ResponseWriter)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	walletIdx := s.findWalletIdx(walletID)
	if walletIdx == -1 {
		return stdserver.WalletAdminOperation{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
				stdserver.ApplicationErrorCodeWalletNotFound, "wallet not found")
		}
	}
	wallet := s.wallets[walletIdx]

	switch {
	case wallet.Status == stdserver.WalletStatusArchived:
		return stdserver.WalletAdminOperation{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletAlreadyArchived, "wallet is archived")
		}
	case wallet.Status == stdserver.WalletStatusUpgrading || s.hasPendingUpgrade(walletID):
		return stdserver.WalletAdminOperation{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletUpgradeInProgress, "an upgrade of the wallet is in flight")
		}
	case s.hasPendingAdminOperation(walletID):
		return stdserver.WalletAdminOperation{}, func(w http.ResponseWriter) {
			// Uncoded 409, as courier: the in-flight guard is cross-kind.
			writeConflictError(w, "an administrative operation of the wallet is in flight; wait for it to resolve")
		}
	}

	if msg := validateRelayShape(wallet, request.Operation, request.Authorization, "administrative"); msg != "" {
		return stdserver.WalletAdminOperation{}, func(w http.ResponseWriter) {
			writeValidationError(w, msg)
		}
	}

	// The capability must be published by the wallet's recorded version.
	descriptor := s.findCapability(wallet, request.Capability)
	if descriptor == nil {
		return stdserver.WalletAdminOperation{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusConflict, stdserver.CONFLICT,
				stdserver.ApplicationErrorCodeWalletCapabilityNotSupported,
				"the wallet's recorded version does not publish capability "+request.Capability)
		}
	}

	// The calldata must be the published capability packed with the submitted
	// arguments and authorization, byte for byte.
	if msg := checkCapabilityCalldata(*descriptor, request); msg != "" {
		return stdserver.WalletAdminOperation{}, func(w http.ResponseWriter) {
			writeApplicationError(w, http.StatusBadRequest, stdserver.VALIDATIONERROR,
				stdserver.ApplicationErrorCodeWalletAdminOperationPayloadMismatch, msg)
		}
	}

	now := time.Now().Unix()
	adminOp := stdserver.WalletAdminOperation{
		AdminOperationId: uuid.New(),
		WalletId:         walletID,
		Capability:       request.Capability,
		Arguments:        request.Arguments,
		AuthorizedKey:    mockAuthorizedKey(s.wallets[walletIdx]),
		Outcome:          stdserver.WalletActionOutcomePending,
		RequestedBy:      mockSubject,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	s.adminOps = append(s.adminOps, adminOp)
	return adminOp, nil
}

func (s *MockServer) CreateWalletAdminOperation(w http.ResponseWriter, r *http.Request, walletID openapiTypes.UUID) {
	var request stdserver.CreateWalletAdminOperation
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	adminOp, reject := s.admitWalletAdminOperation(walletID, request)
	if reject != nil {
		reject(w)
		return
	}

	// Mirror the real lifecycle: the operation settles asynchronously
	go func() {
		time.Sleep(50 * time.Millisecond)
		s.completeWalletAdminOperation(adminOp.AdminOperationId)
	}()

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(adminOp)
}

// findCapability returns the descriptor the wallet's recorded version
// publishes under name, or nil. Callers hold the lock.
func (s *MockServer) findCapability(wallet stdserver.Wallet, name string) *stdserver.WalletCapabilityDescriptor {
	if wallet.ImplementationVersion == nil {
		return nil
	}
	version := s.findTypeVersion(wallet.WalletType, *wallet.ImplementationVersion)
	if version == nil {
		return nil
	}
	for i := range version.Capabilities {
		if version.Capabilities[i].Name == name {
			return &version.Capabilities[i]
		}
	}
	return nil
}

// checkCapabilityCalldata re-packs the published capability call from the
// submission and compares it against the operation's transaction calldata,
// byte for byte. Returns the mismatch detail, or "".
func checkCapabilityCalldata(descriptor stdserver.WalletCapabilityDescriptor, request stdserver.CreateWalletAdminOperation) string {
	opID, ok := new(big.Int).SetString(request.Authorization.WalletOperationId, 10)
	if !ok {
		return "authorization wallet_operation_id must be a decimal integer"
	}
	signature, err := hex.DecodeString(strings.TrimPrefix(strings.TrimPrefix(request.Authorization.Signature, "0x"), "0X"))
	if err != nil {
		return "authorization signature is not hex"
	}
	want, err := adminop.PackCapabilityCall(descriptor.AbiFragment, request.Arguments,
		opID, big.NewInt(request.Authorization.Deadline), signature)
	if err != nil {
		return err.Error()
	}
	got, err := hex.DecodeString(strings.TrimPrefix(strings.TrimPrefix(request.Operation.Transactions[0].Data, "0x"), "0X"))
	if err != nil {
		return "transaction data is not hex"
	}
	if !bytes.Equal(want, got) {
		return "the calldata is not the published capability packed with the submitted arguments and authorization"
	}
	return ""
}

func (s *MockServer) ListWalletAdminOperations(w http.ResponseWriter, r *http.Request, walletID openapiTypes.UUID, params stdserver.ListWalletAdminOperationsParams) {
	limit := 50
	offset := 0
	if params.Limit != nil && *params.Limit > 0 {
		limit = *params.Limit
	}
	if params.Offset != nil && *params.Offset >= 0 {
		offset = int(*params.Offset)
	}

	s.mu.RLock()
	if s.findWalletIdx(walletID) == -1 {
		s.mu.RUnlock()
		writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
			stdserver.ApplicationErrorCodeWalletNotFound, "wallet not found")
		return
	}
	adminOps := make([]stdserver.WalletAdminOperation, len(s.adminOps))
	copy(adminOps, s.adminOps)
	s.mu.RUnlock()

	filtered := []stdserver.WalletAdminOperation{}
	for _, op := range adminOps {
		if op.WalletId != walletID {
			continue
		}
		filtered = append(filtered, op)
	}

	end := offset + limit
	if end > len(filtered) {
		end = len(filtered)
	}
	data := []stdserver.WalletAdminOperation{}
	if offset < len(filtered) {
		data = filtered[offset:end]
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(stdserver.WalletAdminOperationList{Data: data, HasMore: end < len(filtered)})
}

func (s *MockServer) GetWalletAdminOperation(w http.ResponseWriter, r *http.Request, walletID openapiTypes.UUID, adminOperationID openapiTypes.UUID) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.findWalletIdx(walletID) == -1 {
		writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
			stdserver.ApplicationErrorCodeWalletNotFound, "wallet not found")
		return
	}
	for _, op := range s.adminOps {
		if op.WalletId == walletID && op.AdminOperationId == adminOperationID {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(op)
			return
		}
	}
	writeApplicationError(w, http.StatusNotFound, stdserver.NOTFOUND,
		stdserver.ApplicationErrorCodeWalletAdminOperationNotFound, "wallet admin operation not found")
}

// ============================================================================
// HELPER METHODS (INTERNAL)
// ============================================================================

// mockDefaultWalletTypeVersion is the version label the mock's catalog seeds
// as the default for every known wallet type. Taken from the API spec examples.
const mockDefaultWalletTypeVersion = "2025.06.0"

// mockNextWalletTypeVersion is the newer version the mock's catalog seeds as
// an active, non-default upgrade target carrying administrative capabilities.
const mockNextWalletTypeVersion = "2025.09.0"

// mockDefaultChainSelector is one network the seeded catalog deploys to.
// Defaults are per network, so wallets created on any other chain get no
// implementation version, as with a network that has no default.
const mockDefaultChainSelector = "1337"

// mockSepoliaChainSelector is the Ethereum Sepolia chain selector, also seeded
// in the catalog. Flows that sign need a selector the chain-selectors package
// resolves to a real chain ID, which "1337" is not.
const mockSepoliaChainSelector = "16015286601757825753"

// mockDefaultImplementationAddress is the seeded default deployment's
// implementation address. Lowercase hex, as the API returns it.
const mockDefaultImplementationAddress = "0x5fbdb2315678afecb367f032d93f642f64180aa3"

// mockNextImplementationAddress is the seeded upgrade target's implementation
// address. Lowercase hex, as the API returns it.
const mockNextImplementationAddress = "0x9fe46736679d2d9a65f0992f2272de9f3c7fa6e0"

// mockSubject is the fixed actor the mock attributes records to, since the
// mock has no auth context.
var mockSubject = stdserver.Subject{
	SubjectId:   "mock",
	SubjectName: "Mock Server",
	SubjectType: stdserver.SubjectTypeApiKey,
}

// defaultWalletTypeCatalog seeds two active versions per known wallet type:
// the default with no capabilities, and a newer non-default target publishing
// the administrative capabilities of its family. The catalog is
// operator-managed (there is no tenant create endpoint), so the mock
// pre-populates it. The capability descriptors mirror the pinned contracts in
// chainlink-smart-accounts' AdminOperationLib.
func defaultWalletTypeCatalog() []stdserver.WalletTypeVersion {
	now := time.Now().Unix()
	walletTypes := []stdserver.WalletType{
		stdserver.WalletTypeECDSA,
		stdserver.WalletTypeProtectedECDSA,
		stdserver.WalletTypeProtectedRSA,
		stdserver.WalletTypeRSA,
	}
	deployments := func(address string, isDefault bool) []stdserver.WalletTypeVersionDeployment {
		out := make([]stdserver.WalletTypeVersionDeployment, 0, 2)
		for _, chain := range []string{mockDefaultChainSelector, mockSepoliaChainSelector} {
			out = append(out, stdserver.WalletTypeVersionDeployment{
				ChainSelector:         chain,
				ImplementationAddress: address,
				IsDefault:             isDefault,
			})
		}
		return out
	}
	versions := make([]stdserver.WalletTypeVersion, 0, 2*len(walletTypes))
	for _, wt := range walletTypes {
		versions = append(versions, stdserver.WalletTypeVersion{
			WalletType:            wt,
			ImplementationVersion: mockDefaultWalletTypeVersion,
			IsUpgradeable:         true,
			Status:                stdserver.WalletTypeVersionStatusActive,
			Capabilities:          []stdserver.WalletCapabilityDescriptor{},
			Deployments:           deployments(mockDefaultImplementationAddress, true),
			CreatedAt:             now,
		})
		versions = append(versions, stdserver.WalletTypeVersion{
			WalletType:            wt,
			ImplementationVersion: mockNextWalletTypeVersion,
			IsUpgradeable:         true,
			Status:                stdserver.WalletTypeVersionStatusActive,
			Capabilities:          mockCapabilities(wt),
			Deployments:           deployments(mockNextImplementationAddress, false),
			CreatedAt:             now,
		})
	}
	return versions
}

// mockCapabilities returns the administrative capabilities a wallet type's
// implementation publishes, mirroring the contract's signed siblings.
func mockCapabilities(walletType stdserver.WalletType) []stdserver.WalletCapabilityDescriptor {
	trailing := []map[string]any{
		{"name": "opId", "type": "uint256"},
		{"name": "deadline", "type": "uint256"},
		{"name": "signature", "type": "bytes"},
	}
	fragment := func(name string, inputs ...map[string]any) map[string]any {
		all := append(append([]map[string]any{}, inputs...), trailing...)
		return map[string]any{
			"type":            "function",
			"name":            name,
			"inputs":          all,
			"outputs":         []map[string]any{},
			"stateMutability": "nonpayable",
		}
	}
	capabilities := []stdserver.WalletCapabilityDescriptor{
		{
			Name: "cancelOperation",
			AbiFragment: fragment("cancelOperationWithAuthorization",
				map[string]any{"name": "operationID", "type": "uint256"}),
			Eip712Type: "CancelOperationAuthorization(uint256 operationID,uint256 opId,uint256 deadline)",
		},
		{
			Name: "cancelAdminOperation",
			AbiFragment: fragment("cancelAdminOperationWithAuthorization",
				map[string]any{"name": "adminOperationID", "type": "uint256"}),
			Eip712Type: "CancelAdminOperationAuthorization(uint256 adminOperationID,uint256 opId,uint256 deadline)",
		},
	}
	switch walletType {
	case stdserver.WalletTypeECDSA, stdserver.WalletTypeProtectedECDSA:
		capabilities = append(capabilities, stdserver.WalletCapabilityDescriptor{
			Name: "setSignerAllowed",
			AbiFragment: fragment("setSignerAllowedWithAuthorization",
				map[string]any{"name": "signer", "type": "address"},
				map[string]any{"name": "allowed", "type": "bool"}),
			Eip712Type: "SetSignerAllowedAuthorization(address signer,bool allowed,uint256 opId,uint256 deadline)",
		})
	case stdserver.WalletTypeRSA, stdserver.WalletTypeProtectedRSA:
		capabilities = append(capabilities, stdserver.WalletCapabilityDescriptor{
			Name: "setSignerAllowed",
			AbiFragment: fragment("setSignerAllowedWithAuthorization",
				map[string]any{"name": "e", "type": "bytes"},
				map[string]any{"name": "n", "type": "bytes"},
				map[string]any{"name": "allowed", "type": "bool"}),
			Eip712Type: "SetRsaSignerAllowedAuthorization(bytes e,bytes n,bool allowed,uint256 opId,uint256 deadline)",
		})
	}
	if walletType == stdserver.WalletTypeProtectedECDSA || walletType == stdserver.WalletTypeProtectedRSA {
		capabilities = append(capabilities, stdserver.WalletCapabilityDescriptor{
			Name: "attachPolicyEngine",
			AbiFragment: fragment("attachPolicyEngineWithAuthorization",
				map[string]any{"name": "policyEngine", "type": "address"}),
			Eip712Type: "AttachPolicyEngineAuthorization(address policyEngine,uint256 opId,uint256 deadline)",
		})
	}
	return capabilities
}

// defaultVersion returns the version new wallets of walletType deploy at on
// chainSelector. typeVersions is immutable after NewMockServer, so it is safe
// to read unlocked.
func (s *MockServer) defaultVersion(walletType stdserver.WalletType, chainSelector stdserver.ChainSelector) (string, bool) {
	for _, v := range s.typeVersions {
		if v.WalletType != walletType {
			continue
		}
		for _, d := range v.Deployments {
			if d.ChainSelector == chainSelector && d.IsDefault {
				return v.ImplementationVersion, true
			}
		}
	}
	return "", false
}

// mockAuthorizedKey picks a plausible signing key for the wallet: the first
// allowed ECDSA signer when present, otherwise the wallet owner address. The
// mock does not recover signers from signatures.
func mockAuthorizedKey(wallet stdserver.Wallet) stdserver.EthereumAddress {
	if len(wallet.AllowedEcdsaSigners) > 0 {
		return wallet.AllowedEcdsaSigners[0]
	}
	return wallet.WalletOwnerAddress
}

// completeWalletUpgrade transitions a pending upgrade to "succeeded" and moves
// the wallet onto the target version.
func (s *MockServer) completeWalletUpgrade(upgradeID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, up := range s.upgrades {
		if up.UpgradeId != upgradeID || up.Outcome != stdserver.WalletActionOutcomePending {
			continue
		}
		now := time.Now().Unix()
		s.upgrades[i].Outcome = stdserver.WalletActionOutcomeSucceeded
		s.upgrades[i].UpdatedAt = now
		for j, wallet := range s.wallets {
			if wallet.WalletId == up.WalletId && wallet.Status == stdserver.WalletStatusUpgrading {
				toVersion := s.upgrades[i].ToVersion
				s.wallets[j].Status = stdserver.WalletStatusDeployed
				s.wallets[j].ImplementationVersion = &toVersion
			}
		}
		return
	}
}

// completeWalletAdminOperation transitions a pending admin operation to "succeeded".
func (s *MockServer) completeWalletAdminOperation(adminOperationID uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, op := range s.adminOps {
		if op.AdminOperationId == adminOperationID && op.Outcome == stdserver.WalletActionOutcomePending {
			now := time.Now().Unix()
			s.adminOps[i].Outcome = stdserver.WalletActionOutcomeSucceeded
			s.adminOps[i].UpdatedAt = now
			return
		}
	}
}

// scheduleWatcherArchive schedules the transition of a watcher from "archiving" to "archived" after a delay.
func scheduleWatcherArchive(id uuid.UUID, delay time.Duration, archiveFn func(uuid.UUID) bool) {
	go func() {
		time.Sleep(delay)
		archiveFn(id)
	}()
}

// archiveWatcher transitions a watcher from "archiving" to "archived" status.
func (s *MockServer) archiveWatcher(watcherID uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	for i, w := range s.watchers {
		if w.WatcherId == watcherID && w.Status == stdserver.WatcherStatusArchiving {
			s.watchers[i].Status = stdserver.WatcherStatusArchived
			return true
		}
	}
	return false
}
