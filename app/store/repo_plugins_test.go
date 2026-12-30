package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestPluginRepositoryCRUDAndPlatformAccountBindings(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "plugins.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	// 1. System settings plugin_store_url roundtrip
	if _, err := st.UpdateSystemSettings(map[string]string{
		"plugin_store_url": "https://store.example.com/registry.json",
	}); err != nil {
		t.Fatalf("UpdateSystemSettings: %v", err)
	}
	if got := st.GetSystemSettings().PluginStoreURL; got != "https://store.example.com/registry.json" {
		t.Fatalf("expected PluginStoreURL saved, got %q", got)
	}

	// 2. Upsert & Get & List plugins
	rec, err := st.UpsertPlugin(PluginUpsertInput{
		ID:           "openai-compat",
		Kind:         "openai-compat",
		DisplayName:  "OpenAI Compatible",
		Version:      "1.0.0",
		Runtime:      "process",
		Source:       "upload",
		BinaryPath:   "/app/conf/plugins/openai-compat/openai-compat",
		InstallDir:   "/app/conf/plugins/openai-compat",
		SHA256:       "abc123",
		ManifestJSON: `{"schema_version":1,"id":"openai-compat","kind":"openai-compat"}`,
		ConfigJSON:   `{"default_base_url":"https://api.openai.com/v1"}`,
		Enabled:      true,
		Status:       "active",
	})
	if err != nil {
		t.Fatalf("UpsertPlugin: %v", err)
	}
	if rec.ID != "openai-compat" || !rec.Enabled || rec.Version != "1.0.0" {
		t.Fatalf("unexpected plugin record: %+v", rec)
	}
	if byKind := st.GetPluginByKind("openai-compat"); byKind == nil || byKind.ID != "openai-compat" {
		t.Fatalf("GetPluginByKind failed: %+v", byKind)
	}

	// Conflicting plugin ID attempting to claim same kind must return ErrConflict
	if _, err := st.UpsertPlugin(PluginUpsertInput{
		ID:          "other-id",
		Kind:        "openai-compat",
		DisplayName: "Collision",
		Version:     "1.0.0",
		Runtime:     "process",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict when different plugin ID claims existing kind, got %v", err)
	}

	// Upgrade same ID preserves config_json when ConfigJSON is empty
	upgraded, err := st.UpsertPlugin(PluginUpsertInput{
		ID:           "openai-compat",
		Kind:         "openai-compat",
		DisplayName:  "OpenAI Compatible",
		Version:      "1.1.0",
		Runtime:      "process",
		Source:       "store",
		ManifestJSON: `{"schema_version":1,"id":"openai-compat","kind":"openai-compat","version":"1.1.0"}`,
		Enabled:      true,
		Status:       "active",
	})
	if err != nil {
		t.Fatalf("upgrade UpsertPlugin: %v", err)
	}
	if upgraded.Version != "1.1.0" || upgraded.ConfigJSON != `{"default_base_url":"https://api.openai.com/v1"}` {
		t.Fatalf("upgrade did not preserve existing ConfigJSON: %+v", upgraded)
	}

	// 3. CreateAccount still requires access_token for chatgpt, but allows empty access_token for external plugin platforms
	if _, err := st.CreateAccount(AccountInput{
		Name:     "bad-chatgpt",
		Platform: PlatformChatGPT,
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected chatgpt account without access_token to fail, got %v", err)
	}

	grp, err := st.CreateGroup(GroupInput{
		Name:     "openai-group",
		Platform: "openai-compat",
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	extAcc, err := st.CreateAccount(AccountInput{
		Name:     "ollama-keyless",
		Platform: "openai-compat",
		GroupIDs: []int64{grp.ID},
		BaseURL:  "http://127.0.0.1:11434/v1",
		Extra:    map[string]string{"wire_mode": "chat_completions"},
		Priority: 10,
	})
	if err != nil {
		t.Fatalf("expected non-chatgpt plugin account without access_token to succeed, got %v", err)
	}
	if extAcc.BaseURL != "http://127.0.0.1:11434/v1" || extAcc.Platform != "openai-compat" {
		t.Fatalf("unexpected extAcc: %+v", extAcc)
	}

	// 4. CountBindingsByPlatform & ListSchedulableAccountsByPlatform
	gCount, aCount := st.CountBindingsByPlatform("openai-compat")
	if gCount != 1 || aCount != 1 {
		t.Fatalf("expected 1 group and 1 account bound, got groups=%d accounts=%d", gCount, aCount)
	}
	sched := st.ListSchedulableAccountsByPlatform("openai-compat", grp.ID)
	if len(sched) != 1 || sched[0].ID != extAcc.ID {
		t.Fatalf("expected 1 schedulable account for openai-compat group %d, got %+v", grp.ID, sched)
	}

	// 5. SetPluginEnabled / UpdatePluginConfig / DeletePlugin
	if _, err := st.SetPluginEnabled("openai-compat", false, "disabled", ""); err != nil {
		t.Fatalf("SetPluginEnabled: %v", err)
	}
	if _, err := st.UpdatePluginConfig("openai-compat", `{"timeout_sec":60}`); err != nil {
		t.Fatalf("UpdatePluginConfig: %v", err)
	}
	if got := st.GetPlugin("openai-compat"); got == nil || got.Enabled || got.ConfigJSON != `{"timeout_sec":60}` {
		t.Fatalf("unexpected updated plugin: %+v", got)
	}
	if err := st.DeletePlugin("openai-compat"); err != nil {
		t.Fatalf("DeletePlugin: %v", err)
	}
	if st.GetPlugin("openai-compat") != nil {
		t.Fatalf("expected plugin deleted")
	}
}

func TestExternalAccountDoesNotFallbackToChatGPTGroupAndRejectsCrossPlatformGroup(t *testing.T) {
	st, err := InitAt(filepath.Join(t.TempDir(), "cross_plat_group.db"))
	if err != nil {
		t.Fatalf("InitAt: %v", err)
	}
	defer st.Close()

	allGroups := st.ListAllGroups()
	if len(allGroups) == 0 || allGroups[0].Platform != PlatformChatGPT {
		t.Fatalf("expected built-in default chatgpt group, got %+v", allGroups)
	}
	defaultChatGPTGroup := allGroups[0]

	// 1. Creating external platform account without GroupIDs when no external group exists yet -> stays ungrouped (0 groups), NOT bound to chatgpt default group!
	ungrouped, err := st.CreateAccount(AccountInput{
		Name:        "ungrouped-openai",
		Platform:    "openai-compat",
		AccessToken: "sk-123",
	})
	if err != nil {
		t.Fatalf("CreateAccount ungrouped external: %v", err)
	}
	if len(ungrouped.GroupIDs) != 0 {
		t.Fatalf("expected external account not to silently bind chatgpt group, got GroupIDs=%v", ungrouped.GroupIDs)
	}

	// 2. Explicitly binding external platform account to chatgpt group -> ErrInvalidInput
	if _, err := st.CreateAccount(AccountInput{
		Name:        "cross-bind-bad",
		Platform:    "openai-compat",
		GroupIDs:    []int64{defaultChatGPTGroup.ID},
		AccessToken: "sk-456",
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when binding openai-compat account to chatgpt group, got %v", err)
	}

	// 3. Updating external platform account to bind chatgpt group -> ErrInvalidInput
	badIDs := []int64{defaultChatGPTGroup.ID}
	if _, err := st.UpdateAccount(ungrouped.ID, AccountUpdate{
		GroupIDs: &badIDs,
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput on UpdateAccount cross-platform group binding, got %v", err)
	}
}
