package service

import (
	"chat2api/app/store"
	"chat2api/app/types/completions"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
)

// 进程重启（内存 affinity 清空）后仍能从 SQLite 恢复会话绑定，继续只发新增 tail，
// 避免把整段历史当新会话重发导致上游 413 message_length_exceeds_limit。
func TestConversationAffinityPersistsAcrossRestart(t *testing.T) {
	t.Setenv("CHAT2API_ADMIN_EMAIL", "")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "")
	st, err := store.InitAt(filepath.Join(t.TempDir(), "affinity.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
		convAffinity.Reset()
	})

	turn1 := []completions.ApiMessage{userMsg("记住：项目代号是蓝鲸")}
	convAffinity.Save("responses:pc:thread-1", turn1, "conv-persist-1", "msg-persist-1")

	// 模拟进程重启：清空内存缓存
	convAffinity.Reset()
	if _, ok := st.GetConversationAffinity(autoConversationKey("responses:pc:thread-1", turn1)); !ok {
		t.Fatal("affinity record not persisted in sqlite")
	}

	turn2 := []completions.ApiMessage{
		userMsg("记住：项目代号是蓝鲸"),
		assistantMsg("已记住"),
		userMsg("项目代号是什么？"),
	}
	rec, tail, ok := convAffinity.Lookup("responses:pc:thread-1", turn2)
	if !ok {
		t.Fatal("expected affinity hit after simulated restart")
	}
	if rec.conversationID != "conv-persist-1" || rec.lastMessageID != "msg-persist-1" {
		t.Fatalf("rec=%+v", rec)
	}
	if tail != 2 || turn2[tail].Content != "项目代号是什么？" {
		t.Fatalf("tail=%d", tail)
	}

	// 编辑历史后不应命中持久化记录
	edited := []completions.ApiMessage{userMsg("被改写的开场白"), assistantMsg("已记住"), userMsg("继续")}
	if _, _, ok := convAffinity.Lookup("responses:pc:thread-1", edited); ok {
		t.Fatal("edited history should not hit persisted affinity")
	}
}

func TestTenantAffinityScopeIsolatesUsersAndPinsAccountAcrossRestart(t *testing.T) {
	t.Setenv("CHAT2API_ADMIN_EMAIL", "")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "")
	st, err := store.InitAt(filepath.Join(t.TempDir(), "affinity_tenant.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
		convAffinity.Reset()
	})

	gin.SetMode(gin.TestMode)
	makeCtx := func(key *store.APIKey, bearer string) *gin.Context {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest("POST", "/v1/responses", nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if key != nil {
			req = req.WithContext(store.WithAPIKey(req.Context(), key))
		}
		c.Request = req
		return c
	}

	cTenantA := makeCtx(&store.APIKey{ID: 101, UserID: 1, GroupID: 1}, "sk-tenant-a")
	cTenantB := makeCtx(&store.APIKey{ID: 202, UserID: 2, GroupID: 1}, "sk-tenant-b")

	scopeA := tenantAffinityScope(cTenantA, "responses:pc:default")
	scopeB := tenantAffinityScope(cTenantB, "responses:pc:default")
	if scopeA == scopeB {
		t.Fatalf("tenant scopes collided: %q", scopeA)
	}

	turn1 := []completions.ApiMessage{userMsg("Hello")}
	convAffinity.SaveWithAccount(scopeA, turn1, "conv-tenant-A", "msg-A1", 77)

	turn2 := []completions.ApiMessage{userMsg("Hello"), assistantMsg("Hi!"), userMsg("What did we talk about?")}
	if _, _, ok := convAffinity.Lookup(scopeB, turn2); ok {
		t.Fatal("Tenant B must NOT match Tenant A's conversation affinity!")
	}

	// Simulate restart and ensure pinned StoreAccountID=77 is restored from SQLite
	convAffinity.Reset()
	rec, tail, ok := convAffinity.Lookup(scopeA, turn2)
	if !ok || rec.conversationID != "conv-tenant-A" || rec.accountID != 77 || tail != 2 {
		t.Fatalf("expected Tenant A hit with pinned accountID=77, got ok=%v rec=%+v tail=%d", ok, rec, tail)
	}
}

func TestConversationAffinityStoreSaveLoad(t *testing.T) {
	t.Setenv("CHAT2API_ADMIN_EMAIL", "")
	t.Setenv("CHAT2API_ADMIN_PASSWORD", "")
	st, err := store.InitAt(filepath.Join(t.TempDir(), "affinity_ops.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	rec := store.ConversationAffinity{
		Key: "k1", ConversationID: "conv-1", LastMessageID: "msg-1",
		RawCount: 3, RawDigest: "digest", UpdatedAt: 1700000000,
	}
	if err := st.SaveConversationAffinity(rec); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, ok := st.GetConversationAffinity("k1")
	if !ok || got.ConversationID != "conv-1" || got.LastMessageID != "msg-1" || got.RawCount != 3 || got.RawDigest != "digest" {
		t.Fatalf("get = %+v ok=%v", got, ok)
	}
	rec.ConversationID = "conv-2"
	if err := st.SaveConversationAffinity(rec); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, _ = st.GetConversationAffinity("k1")
	if got.ConversationID != "conv-2" {
		t.Fatalf("upsert failed: %+v", got)
	}
	if err := st.DeleteConversationAffinity("k1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := st.GetConversationAffinity("k1"); ok {
		t.Fatal("expected deleted")
	}
}
