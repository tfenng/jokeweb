package main

import "testing"

func TestParseLLMResponse(t *testing.T) {
	raw := []byte(`{
		"id": "gen-123",
		"model": "openrouter/free",
		"choices": [
			{
				"message": {
					"content": "程序员去酒吧，只点了一个 bug 修复。",
					"reasoning": "先构造一个关于程序员和 bug 的短笑话。"
				}
			}
		],
		"usage": {
			"prompt_tokens": 9,
			"completion_tokens": 16,
			"total_tokens": 25
		}
	}`)

	resp, err := parseLLMResponse(raw)
	if err != nil {
		t.Fatalf("parseLLMResponse returned error: %v", err)
	}

	if resp.Joke != "程序员去酒吧，只点了一个 bug 修复。" {
		t.Fatalf("unexpected joke: %q", resp.Joke)
	}

	if resp.Thinking != "先构造一个关于程序员和 bug 的短笑话。" {
		t.Fatalf("unexpected thinking: %q", resp.Thinking)
	}

	if resp.Model != "openrouter/free" {
		t.Fatalf("unexpected model: %q", resp.Model)
	}

	if resp.TotalTok != 25 {
		t.Fatalf("unexpected total tokens: %d", resp.TotalTok)
	}
}

func TestFlattenTextFromParts(t *testing.T) {
	input := []any{
		map[string]any{"text": "第一段"},
		map[string]any{"content": "第二段"},
	}

	got := flattenText(input)
	want := "第一段\n第二段"
	if got != want {
		t.Fatalf("unexpected flattenText result: got %q want %q", got, want)
	}
}

func TestParseLLMResponseError(t *testing.T) {
	raw := []byte(`{
		"error": {
			"message": "Provider returned error",
			"code": 404,
			"metadata": {
				"raw": "404 page not found",
				"provider_name": "Nvidia"
			}
		}
	}`)

	_, err := parseLLMResponse(raw)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	want := "Provider returned error (provider=Nvidia, raw=404 page not found)"
	if err.Error() != want {
		t.Fatalf("unexpected error: got %q want %q", err.Error(), want)
	}
}

func TestResolvePort(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		envPort string
		want    string
		wantErr bool
	}{
		{name: "default", want: "8080"},
		{name: "env port", envPort: "9090", want: "9090"},
		{name: "arg overrides env", args: []string{"16666"}, envPort: "9090", want: "16666"},
		{name: "invalid arg", args: []string{"abc"}, wantErr: true},
		{name: "invalid range", args: []string{"70000"}, wantErr: true},
		{name: "unsafe browser port", args: []string{"6666"}, wantErr: true},
		{name: "safe custom port", args: []string{"16666"}, want: "16666"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolvePort(tt.args, tt.envPort)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("resolvePort returned error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("unexpected port: got %q want %q", got, tt.want)
			}
		})
	}
}

func TestValidateConfig(t *testing.T) {
	cfg := appConfig{
		API: apiConfig{
			URL:            "https://openrouter.ai/api/v1/chat/completions",
			APIKey:         "token",
			Model:          "openrouter/free",
			Prompt:         "写一句关于程序员的笑话",
			TimeoutSeconds: 45,
			MaxRetries:     2,
		},
	}

	if err := validateConfig(cfg); err != nil {
		t.Fatalf("validateConfig returned error: %v", err)
	}
}

func TestValidateConfigMissingField(t *testing.T) {
	cfg := appConfig{}

	if err := validateConfig(cfg); err == nil {
		t.Fatal("expected error, got nil")
	}
}
