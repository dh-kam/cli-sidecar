package server

import (
	"encoding/base64"
	"fmt"
	"log"
	"os"
	"strings"
)

func processInlineData(req *geminiGenerateContentRequest) ([]string, error) {
	var tempFiles []string

	if req.SystemInstruction != nil {
		files, err := processContentParts(&req.SystemInstruction.Parts)
		if err != nil {
			cleanupTempFiles(tempFiles)
			return nil, err
		}
		tempFiles = append(tempFiles, files...)
	}

	for i := range req.Contents {
		files, err := processContentParts(&req.Contents[i].Parts)
		if err != nil {
			cleanupTempFiles(tempFiles)
			return nil, err
		}
		tempFiles = append(tempFiles, files...)
	}

	return tempFiles, nil
}

func processContentParts(parts *[]geminiPart) ([]string, error) {
	var tempFiles []string
	for i := range *parts {
		part := &(*parts)[i]
		if part.InlineData == nil || part.InlineData.Data == "" {
			continue
		}

		data, err := base64.StdEncoding.DecodeString(part.InlineData.Data)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 in inline data (mime type %s): %w", part.InlineData.MIMEType, err)
		}

		ext := mimeTypeToExtension(part.InlineData.MIMEType)
		tmpFile, err := os.CreateTemp("", "cli-sidecar-*"+ext)
		if err != nil {
			return nil, fmt.Errorf("failed to create temp file: %w", err)
		}

		if _, err := tmpFile.Write(data); err != nil {
			tmpFile.Close()
			os.Remove(tmpFile.Name())
			return nil, fmt.Errorf("failed to write temp file: %w", err)
		}
		if err := tmpFile.Close(); err != nil {
			os.Remove(tmpFile.Name())
			return nil, fmt.Errorf("failed to close temp file: %w", err)
		}

		tempFiles = append(tempFiles, tmpFile.Name())

		if part.Text != "" {
			part.Text += " @" + tmpFile.Name()
		} else {
			part.Text = "@" + tmpFile.Name()
		}
		part.InlineData = nil
	}
	return tempFiles, nil
}

func mimeTypeToExtension(mime string) string {
	switch {
	case strings.Contains(mime, "png"):
		return ".png"
	case strings.Contains(mime, "jpeg"), strings.Contains(mime, "jpg"):
		return ".jpg"
	case strings.Contains(mime, "gif"):
		return ".gif"
	case strings.Contains(mime, "webp"):
		return ".webp"
	case strings.Contains(mime, "svg"):
		return ".svg"
	case strings.Contains(mime, "mp4"):
		return ".mp4"
	case strings.Contains(mime, "pdf"):
		return ".pdf"
	default:
		if idx := strings.LastIndex(mime, "/"); idx >= 0 {
			return "." + mime[idx+1:]
		}
		return ".bin"
	}
}

func cleanupTempFiles(files []string) {
	for _, f := range files {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			log.Printf("warning: failed to remove temp file %s: %v", f, err)
		}
	}
}
