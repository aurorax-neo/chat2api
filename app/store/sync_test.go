package store

import (
	"chat2api/app/token_pool"
	"path/filepath"
	"sync"
	"testing"
)

func TestSyncPoolBindsActiveProxyAndSkipsInactive(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "sync.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	g1 := st.ListAllGroups()[0]
	g2, _ := st.CreateGroup(GroupInput{Name: "g2", Platform: PlatformChatGPT, Status: StatusActive})
	pActive, _ := st.CreateProxy(ProxyInput{Name: "p-on", Protocol: "http", Host: "10.0.0.1", Port: 8080, Status: StatusActive})
	pDisabled, _ := st.CreateProxy(ProxyInput{Name: "p-off", Protocol: "http", Host: "10.0.0.2", Port: 8080, Status: StatusInactive})

	a1, _ := st.CreateAccount(AccountInput{Name: "a1", Platform: PlatformChatGPT, AccessToken: "tok1", GroupIDs: []int64{g1.ID, g2.ID}, ProxyID: pActive.ID, Priority: 10, Concurrency: 4})
	_, _ = st.CreateAccount(AccountInput{Name: "a2-disabled-proxy", Platform: PlatformChatGPT, AccessToken: "tok2", GroupIDs: []int64{g1.ID}, ProxyID: pDisabled.ID, Priority: 20, Concurrency: 2})
	schedFalse := false
	_, _ = st.CreateAccount(AccountInput{Name: "a3-unsched", Platform: PlatformChatGPT, AccessToken: "tok3", GroupIDs: []int64{g1.ID}, Schedulable: &schedFalse})
	a4, _ := st.CreateAccount(AccountInput{Name: "a4-err", Platform: PlatformChatGPT, AccessToken: "tok4", GroupIDs: []int64{g1.ID}})
	st.SetAccountError(a4.ID, "401 unauthorized")
	a5, _ := st.CreateAccount(AccountInput{Name: "a5-unbound", Platform: PlatformChatGPT, AccessToken: "tok5", GroupIDs: []int64{g1.ID}, ProxyID: 0})

	st.SyncPool()
	pool := token_pool.GetAccessTokenPool()
	if pool.Size() != 2 {
		t.Fatalf("expected exactly 2 schedulable active accounts (a1 + a5, excluding disabled-proxy a2), got %d", pool.Size())
	}

	tok1, rel1 := pool.AcquireForGroup(g2.ID)
	if tok1 == nil || tok1.StoreAccountID != a1.ID {
		t.Fatalf("expected a1 for g2, got %+v", tok1)
	}
	if tok1.Proxy != "http://10.0.0.1:8080" || tok1.Concurrency != 4 || tok1.Priority != 10 {
		t.Fatalf("unexpected a1 pool meta: %+v", tok1)
	}
	rel1()

	if meta2 := pool.FindByToken("Bearer tok2"); meta2 != nil {
		t.Fatalf("expected account bound to disabled proxy to fail closed (excluded from pool), got %+v", meta2)
	}
	if meta5 := pool.FindByToken("Bearer tok5"); meta5 == nil || meta5.StoreAccountID != a5.ID || meta5.Proxy != "" {
		t.Fatalf("expected unbound account a5 in pool with empty proxy, got %+v", meta5)
	}
}

func TestSyncPoolPreservesDeviceIDSessionAndPersonalTeamRule(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "sync_meta.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	g1 := st.ListAllGroups()[0]
	_, _ = st.CreateAccount(AccountInput{
		Name:         "personal-free",
		Platform:     PlatformChatGPT,
		AccessToken:  "tok-personal",
		SessionToken: "sess-personal",
		AccountID:    "acc-personal-uuid",
		GroupIDs:     []int64{g1.ID},
		Extra:        map[string]string{"structure": "personal", "device_id": "dev-sync-1"},
	})
	_, _ = st.CreateAccount(AccountInput{
		Name:       "team-ws",
		Platform:   PlatformChatGPT,
		AccessToken: "tok-team",
		AccountID:  "acc-team-uuid",
		TeamUserID: "acc-team-uuid",
		GroupIDs:   []int64{g1.ID},
		Extra:      map[string]string{"structure": "workspace"},
	})

	st.SyncPool()
	pool := token_pool.GetAccessTokenPool()
	personal := pool.FindByToken("Bearer tok-personal")
	if personal == nil {
		t.Fatalf("personal account not synced")
	}
	if personal.TeamUserID != "" {
		t.Fatalf("personal account must not inherit AccountID as TeamUserID, got %q", personal.TeamUserID)
	}
	if personal.DeviceID != "dev-sync-1" || personal.SessionToken != "sess-personal" {
		t.Fatalf("expected device_id and session_token synced to pool, got device=%q session=%q", personal.DeviceID, personal.SessionToken)
	}
	team := pool.FindByToken("Bearer tok-team")
	if team == nil || team.TeamUserID != "acc-team-uuid" {
		t.Fatalf("expected workspace TeamUserID synced, got %+v", team)
	}
}

func TestEffectiveDeviceIDConsistentAndConcurrentSyncPoolAtomic(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "sync_atomic.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	g1 := st.ListAllGroups()[0]
	a1, _ := st.CreateAccount(AccountInput{
		Name:        "acc-1",
		Platform:    PlatformChatGPT,
		AccessToken: "tok-atomic-1",
		AccountID:   "acc-uuid-1",
		GroupIDs:    []int64{g1.ID},
	})
	_, _ = st.CreateAccount(AccountInput{
		Name:        "acc-2",
		Platform:    PlatformChatGPT,
		AccessToken: "tok-atomic-2",
		AccountID:   "acc-uuid-2",
		GroupIDs:    []int64{g1.ID},
	})
	st.SyncPool()

	pool := token_pool.GetAccessTokenPool()
	meta1 := pool.FindByToken("Bearer tok-atomic-1")
	if meta1 == nil || meta1.DeviceID == "" || meta1.DeviceID != a1.EffectiveDeviceID() {
		t.Fatalf("expected EffectiveDeviceID()=%q to match synced DeviceID=%v", a1.EffectiveDeviceID(), meta1)
	}

	var wg sync.WaitGroup
	errCh := make(chan string, 32)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				st.SyncPool()
			}
		}()
	}
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 30; j++ {
				tok, rel := pool.AcquireForGroup(g1.ID)
				if tok == nil {
					errCh <- "observed transient empty pool during concurrent SyncPool()"
					return
				}
				rel()
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Fatal(msg)
	}
	if pool.Size() != 2 {
		t.Fatalf("expected exact 2 accounts after concurrent SyncPool, got %d", pool.Size())
	}
}
