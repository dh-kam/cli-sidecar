package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
	"github.com/Bhattisahb121/cli-sidecar/internal/session"
	"google.golang.org/genai"
)

func TestGoGeminiSDKGenerateContentAgainstSidecar(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			if !strings.Contains(prompt, "hello from sdk") {
				t.Fatalf("SDK prompt was not forwarded: %q", prompt)
			}
			return &adapter.Response{Output: "sdk generate ok"}, nil
		},
	})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "sdk-key"})
	httpServer := httptest.NewServer(s.httpServer.Handler)
	defer httpServer.Close()

	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:  "sdk-key",
		Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{
			BaseURL:    httpServer.URL + "/gemini/",
			APIVersion: "v1beta",
		},
	})
	if err != nil {
		t.Fatalf("NewClient returned error: %v", err)
	}

	resp, err := client.Models.GenerateContent(
		context.Background(),
		"gemini-2.5-flash",
		genai.Text("hello from sdk"),
		nil,
	)
	if err != nil {
		t.Fatalf("GenerateContent returned error: %v", err)
	}
	if got := resp.Text(); got != "sdk generate ok" {
		t.Fatalf("GenerateContent text = %q", got)
	}
}

func TestGoGeminiSDKStreamGenerateContentAgainstSidecar(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			if !strings.Contains(prompt, "stream from sdk") {
				t.Fatalf("SDK stream prompt was not forwarded: %q", prompt)
			}
			ch := make(chan adapter.StreamChunk, 3)
			ch <- adapter.StreamChunk{Text: "sdk "}
			ch <- adapter.StreamChunk{Text: "stream ok"}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "sdk-key"})
	httpServer := httptest.NewServer(s.httpServer.Handler)
	defer httpServer.Close()

	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:  "sdk-key",
		Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{
			BaseURL:    httpServer.URL + "/gemini/",
			APIVersion: "v1beta",
		},
	})
	if err != nil {
		t.Fatalf("NewClient returned error: %v", err)
	}

	var got strings.Builder
	for resp, err := range client.Models.GenerateContentStream(
		context.Background(),
		"gemini-2.5-flash",
		genai.Text("stream from sdk"),
		nil,
	) {
		if err != nil {
			t.Fatalf("GenerateContentStream returned error: %v", err)
		}
		got.WriteString(resp.Text())
	}
	if got.String() != "sdk stream ok" {
		t.Fatalf("stream text = %q", got.String())
	}
}

func TestGoGeminiSDKGenerateContentWithImageAgainstSidecar(t *testing.T) {
	var capturedPrompt string
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			capturedPrompt = prompt
			return &adapter.Response{Output: "image analyzed ok"}, nil
		},
	})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{
		AuthToken:       "sdk-key",
		MaxRequestBytes: 16 << 20,
	})
	httpServer := httptest.NewServer(s.httpServer.Handler)
	defer httpServer.Close()

	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:  "sdk-key",
		Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{
			BaseURL:    httpServer.URL + "/gemini/",
			APIVersion: "v1beta",
		},
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	imageData := []byte("fake-png-data-for-test")
	contents := []*genai.Content{
		{
			Role: genai.RoleUser,
			Parts: []*genai.Part{
				genai.NewPartFromText("Describe this image"),
				genai.NewPartFromBytes(imageData, "image/png"),
			},
		},
	}

	resp, err := client.Models.GenerateContent(
		context.Background(),
		"gemini-2.5-flash",
		contents,
		nil,
	)
	if err != nil {
		t.Fatalf("GenerateContent with image: %v", err)
	}
	if got := resp.Text(); got != "image analyzed ok" {
		t.Fatalf("response text = %q, want %q", got, "image analyzed ok")
	}

	if !strings.Contains(capturedPrompt, "Describe this image") {
		t.Fatalf("text missing from prompt: %q", capturedPrompt)
	}
	if !strings.Contains(capturedPrompt, "@/tmp/cli-sidecar-") && !strings.Contains(capturedPrompt, "@/var/folders/") && !strings.Contains(capturedPrompt, "@") {
		t.Fatalf("image @filepath missing from prompt: %q", capturedPrompt)
	}
	if !strings.Contains(capturedPrompt, ".png") {
		t.Fatalf(".png extension missing from prompt: %q", capturedPrompt)
	}
}
