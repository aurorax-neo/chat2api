package platform_test

import (
	"chat2api/app/platform"
	_ "chat2api/app/platform/chatgpt"
	"chat2api/app/types/responses"
	"context"
	"testing"
)

type dummyPluginAdapter struct {
	kind platform.Kind
}

func (d *dummyPluginAdapter) Kind() platform.Kind { return d.kind }
func (d *dummyPluginAdapter) ExecuteResponses(context.Context, []byte, platform.ExecutionOptions, func(responses.Event) error) (*responses.Response, error) {
	return nil, nil
}
func (d *dummyPluginAdapter) Models(context.Context, *platform.Credentials) ([]platform.Model, error) {
	return []platform.Model{{ID: "m1"}}, nil
}

func TestDynamicPlatformRegistryRemovesPlannedPlaceholders(t *testing.T) {
	descs := platform.Descriptors()
	for _, d := range descs {
		if d.Status == "planned" || d.Kind == platform.OpenAI || d.Kind == platform.Anthropic || d.Kind == platform.Gemini {
			t.Fatalf("expected zero hardcoded planned placeholders in Descriptors(), found %+v", d)
		}
	}
	foundChatGPT := false
	for _, d := range descs {
		if d.Kind == platform.ChatGPT && d.BuiltIn && d.Enabled {
			foundChatGPT = true
		}
	}
	if !foundChatGPT {
		t.Fatalf("expected built-in chatgpt enabled in Descriptors(), got %+v", descs)
	}

	extKind := platform.Kind("openai-compat-test")
	defer platform.UnregisterPlugin(extKind)

	platform.RegisterPlugin(platform.Descriptor{
		ID:          "openai-compat-test",
		Kind:        extKind,
		DisplayName: "OpenAI Compat Test",
		Version:     "1.0.0",
		Runtime:     "process",
		Enabled:     true,
		BuiltIn:     false,
		Status:      "active",
		CredentialSchema: []platform.SchemaField{
			{Key: "access_token", Label: "API Key", Type: "password", Required: true, Secret: true, Target: "access_token"},
		},
	}, &dummyPluginAdapter{kind: extKind})

	if !platform.IsEnabled(extKind) || !platform.IsKnown(extKind) {
		t.Fatalf("expected dynamic plugin %s enabled and known", extKind)
	}
	got, ok := platform.GetDescriptor(extKind)
	if !ok || len(got.CredentialSchema) != 1 || got.Version != "1.0.0" {
		t.Fatalf("unexpected GetDescriptor: ok=%v desc=%+v", ok, got)
	}

	// Disabled plugin remains visible in Descriptors with Enabled=false, but IsEnabled == false
	platform.UpdatePluginDescriptor(platform.Descriptor{
		ID:          "openai-compat-test",
		Kind:        extKind,
		DisplayName: "OpenAI Compat Test",
		Version:     "1.0.0",
		Runtime:     "process",
		Enabled:     false,
		Status:      "disabled",
	})
	platform.UnregisterAdapter(extKind)
	if platform.IsEnabled(extKind) {
		t.Fatalf("expected disabled plugin IsEnabled=false")
	}
	if !platform.IsKnown(extKind) {
		t.Fatalf("expected installed disabled plugin to remain known until UnregisterPlugin")
	}

	platform.UnregisterPlugin(extKind)
	if platform.IsKnown(extKind) || platform.IsEnabled(extKind) {
		t.Fatalf("expected UnregisterPlugin to remove %s completely", extKind)
	}
}
