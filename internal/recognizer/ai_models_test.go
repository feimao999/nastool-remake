package recognizer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestAIClientListModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/models" && r.Header.Get("x-api-key") != "":
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-5"},{"id":"claude-3-5-haiku"}]}`))
		case r.URL.Path == "/v1beta/models":
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-flash","supportedGenerationMethods":["generateContent"]},{"name":"models/text-embedding-004","supportedGenerationMethods":["embedContent"]},{"name":"models/imagen-3.0","supportedGenerationMethods":["generateContent"]}]}`))
		case r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen2.5:14b"},{"id":"deepseek-chat"},{"id":"qwen2.5:14b"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ai := NewAIClient()
	ctx := context.Background()

	models, err := ai.ListModels(ctx, AIConfig{Provider: "openai", BaseURL: srv.URL, APIKey: "sk-test"}, "")
	if err != nil || !reflect.DeepEqual(models, []string{"deepseek-chat", "qwen2.5:14b"}) {
		t.Fatalf("unexpected openai compat models=%v err=%v", models, err)
	}

	claudeModels, err := ai.ListModels(ctx, AIConfig{Provider: "claude", BaseURL: srv.URL, APIKey: "ant-key"}, "")
	if err != nil || !reflect.DeepEqual(claudeModels, []string{"claude-3-5-haiku", "claude-sonnet-4-5"}) {
		t.Fatalf("unexpected claude models=%v err=%v", claudeModels, err)
	}

	geminiModels, err := ai.ListModels(ctx, AIConfig{Provider: "gemini", BaseURL: srv.URL, APIKey: "gem-key"}, "")
	if err != nil || !reflect.DeepEqual(geminiModels, []string{"gemini-2.5-flash"}) {
		t.Fatalf("unexpected gemini models=%v err=%v", geminiModels, err)
	}
}
