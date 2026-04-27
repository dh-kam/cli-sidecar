package server

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

func TestProcessInlineDataSingleImage(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString([]byte("fake-png-bytes"))
	req := geminiGenerateContentRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{Text: "Describe this image"},
					{InlineData: &geminiInlineData{Data: pngData, MIMEType: "image/png"}},
				},
			},
		},
	}

	tempFiles, err := processInlineData(&req)
	if err != nil {
		t.Fatalf("processInlineData returned error: %v", err)
	}
	defer cleanupTempFiles(tempFiles)

	if len(tempFiles) != 1 {
		t.Fatalf("expected 1 temp file, got %d", len(tempFiles))
	}

	if !strings.HasSuffix(tempFiles[0], ".png") {
		t.Fatalf("expected .png extension, got %s", tempFiles[0])
	}

	data, err := os.ReadFile(tempFiles[0])
	if err != nil {
		t.Fatalf("failed to read temp file: %v", err)
	}
	if string(data) != "fake-png-bytes" {
		t.Fatalf("file content = %q, want %q", string(data), "fake-png-bytes")
	}

	if !strings.Contains(req.Contents[0].Parts[1].Text, "@") {
		t.Fatalf("expected @filepath in Text, got %q", req.Contents[0].Parts[1].Text)
	}
	if req.Contents[0].Parts[1].InlineData != nil {
		t.Fatal("InlineData should be nil after processing")
	}
}

func TestProcessInlineDataMultipleImages(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString([]byte("png-bytes"))
	jpgData := base64.StdEncoding.EncodeToString([]byte("jpg-bytes"))
	req := geminiGenerateContentRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{InlineData: &geminiInlineData{Data: pngData, MIMEType: "image/png"}},
					{InlineData: &geminiInlineData{Data: jpgData, MIMEType: "image/jpeg"}},
				},
			},
		},
	}

	tempFiles, err := processInlineData(&req)
	if err != nil {
		t.Fatalf("processInlineData returned error: %v", err)
	}
	defer cleanupTempFiles(tempFiles)

	if len(tempFiles) != 2 {
		t.Fatalf("expected 2 temp files, got %d", len(tempFiles))
	}
	if !strings.HasSuffix(tempFiles[0], ".png") {
		t.Fatalf("first file: expected .png, got %s", tempFiles[0])
	}
	if !strings.HasSuffix(tempFiles[1], ".jpg") {
		t.Fatalf("second file: expected .jpg, got %s", tempFiles[1])
	}
}

func TestProcessInlineDataMixedParts(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString([]byte("img"))
	req := geminiGenerateContentRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{Text: "Hello"},
					{InlineData: &geminiInlineData{Data: pngData, MIMEType: "image/png"}},
					{Text: "World"},
				},
			},
		},
	}

	tempFiles, err := processInlineData(&req)
	if err != nil {
		t.Fatalf("processInlineData returned error: %v", err)
	}
	defer cleanupTempFiles(tempFiles)

	if len(tempFiles) != 1 {
		t.Fatalf("expected 1 temp file, got %d", len(tempFiles))
	}
	if req.Contents[0].Parts[0].Text != "Hello" {
		t.Fatalf("first part text = %q, want %q", req.Contents[0].Parts[0].Text, "Hello")
	}
	if !strings.Contains(req.Contents[0].Parts[1].Text, "@") {
		t.Fatalf("image part text = %q, should contain @filepath", req.Contents[0].Parts[1].Text)
	}
	if req.Contents[0].Parts[2].Text != "World" {
		t.Fatalf("third part text = %q, want %q", req.Contents[0].Parts[2].Text, "World")
	}
}

func TestProcessInlineDataInvalidBase64(t *testing.T) {
	req := geminiGenerateContentRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{InlineData: &geminiInlineData{Data: "!!!not-base64!!!", MIMEType: "image/png"}},
				},
			},
		},
	}

	_, err := processInlineData(&req)
	if err == nil {
		t.Fatal("expected error for invalid base64")
	}
}

func TestProcessInlineDataEmptyData(t *testing.T) {
	req := geminiGenerateContentRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{InlineData: &geminiInlineData{Data: "", MIMEType: "image/png"}},
				},
			},
		},
	}

	tempFiles, err := processInlineData(&req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(tempFiles) != 0 {
		t.Fatalf("expected 0 temp files for empty data, got %d", len(tempFiles))
	}
}

func TestProcessInlineDataTextWithImage(t *testing.T) {
	pngData := base64.StdEncoding.EncodeToString([]byte("img"))
	req := geminiGenerateContentRequest{
		Contents: []geminiContent{
			{
				Role: "user",
				Parts: []geminiPart{
					{Text: "Describe this", InlineData: &geminiInlineData{Data: pngData, MIMEType: "image/png"}},
				},
			},
		},
	}

	tempFiles, err := processInlineData(&req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer cleanupTempFiles(tempFiles)

	if !strings.HasPrefix(req.Contents[0].Parts[0].Text, "Describe this @") {
		t.Fatalf("expected 'Describe this @filepath', got %q", req.Contents[0].Parts[0].Text)
	}
}

func TestCleanupTempFiles(t *testing.T) {
	f1, err := os.CreateTemp("", "cli-sidecar-test-*")
	if err != nil {
		t.Fatal(err)
	}
	f1.Close()
	f2, err := os.CreateTemp("", "cli-sidecar-test-*")
	if err != nil {
		t.Fatal(err)
	}
	f2.Close()

	cleanupTempFiles([]string{f1.Name(), f2.Name()})

	if _, err := os.Stat(f1.Name()); !os.IsNotExist(err) {
		t.Fatalf("file %s should be removed", f1.Name())
	}
	if _, err := os.Stat(f2.Name()); !os.IsNotExist(err) {
		t.Fatalf("file %s should be removed", f2.Name())
	}
}

func TestMimeTypeToExtension(t *testing.T) {
	tests := []struct {
		mime string
		want string
	}{
		{"image/png", ".png"},
		{"image/jpeg", ".jpg"},
		{"image/gif", ".gif"},
		{"image/webp", ".webp"},
		{"image/svg+xml", ".svg"},
		{"video/mp4", ".mp4"},
		{"application/pdf", ".pdf"},
		{"text/plain", ".plain"},
		{"", ".bin"},
	}
	for _, tt := range tests {
		got := mimeTypeToExtension(tt.mime)
		if got != tt.want {
			t.Errorf("mimeTypeToExtension(%q) = %q, want %q", tt.mime, got, tt.want)
		}
	}
}
