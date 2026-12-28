package store

import (
	"chat2api/app/token_pool"
	"path/filepath"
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
	a2, _ := st.CreateAccount(AccountInput{Name: "a2", Platform: PlatformChatGPT, AccessToken: "tok2", GroupIDs: []int64{g1.ID}, ProxyID: pDisabled.ID, Priority: 20, Concurrency: 2})
	schedFalse := false
	_, _ = st.CreateAccount(AccountInput{Name: "a3-unsched", Platform: PlatformChatGPT, AccessToken: "tok3", GroupIDs: []int64{g1.ID}, Schedulable: &schedFalse})
	a4, _ := st.CreateAccount(AccountInput{Name: "a4-err", Platform: PlatformChatGPT, AccessToken: "tok4", GroupIDs: []int64{g1.ID}})
	st.SetAccountError(a4.ID, "401 unauthorized")

	st.SyncPool()
	pool := token_pool.GetAccessTokenPool()
	if pool.Size() != 2 {
		t.Fatalf("expected exactly 2 schedulable active accounts in pool, got %d", pool.Size())
	}

	tok1, rel1 := pool.AcquireForGroup(g2.ID)
	if tok1 == nil || tok1.StoreAccountID != a1.ID {
		t.Fatalf("expected a1 for g2, got %+v", tok1)
	}
	if tok1.Proxy != "http://10.0.0.1:8080" || tok1.Concurrency != 4 || tok1.Priority != 10 {
		t.Fatalf("unexpected a1 pool meta: %+v", tok1)
	}
	rel1()

	meta2 := pool.FindByToken("Bearer tok2")
	if meta2 == nil || meta2.StoreAccountID != a2.ID || meta2.Proxy != "" {
		t.Fatalf("expected disabled proxy to fallback to empty string, got %+v", meta2)
	}
}
