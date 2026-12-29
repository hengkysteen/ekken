package workflow

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"ekken/internal/features/workflow/node"
)

const maxInlineMediaBytes = 25 * 1024 * 1024 // 25 MiB cap for base64 log attachments

type logMediaRef struct {
	Path string `json:"path"`
	Mime string `json:"mime"`
}

func (s *RuntimeService) workflowMediaDir(wfID string) string {
	return filepath.Join(s.dataDir, "logs", "media", safePathSegment(wfID))
}

// CaptureLogMedia inspects a node response generically (without node-specific knowledge)
// and persists either a decoded binary attachment or a safe reference to an existing local file.
func (s *RuntimeService) CaptureLogMedia(wfID string, val any, responseType *node.NodeResponseType) *LogMedia {
	if strings.TrimSpace(wfID) == "" || val == nil {
		return nil
	}

	// 1. Explicit base64 response (e.g. screenshot returning image/png base64)
	if responseType != nil && strings.EqualFold(strings.TrimSpace(responseType.Encoding), "base64") {
		if str, ok := val.(string); ok {
			return s.saveBase64LogMedia(wfID, str, responseType.Mime)
		}
	}

	switch v := val.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		if strings.HasPrefix(strings.ToLower(trimmed), "data:") && strings.Contains(trimmed, ";base64,") {
			return s.saveBase64LogMedia(wfID, trimmed, "")
		}
		if media := s.registerLocalFileMedia(wfID, trimmed, ""); media != nil {
			return media
		}
		return nil

	case map[string]any:
		mimeHint := stringField(v, "mime_type", "mime", "content_type")

		// Prefer local file reference when present on disk (lightweight, supports large video/pdf/image)
		if pathStr := stringField(v, "output_path", "file_path", "path"); pathStr != "" {
			if media := s.registerLocalFileMedia(wfID, pathStr, mimeHint); media != nil {
				return media
			}
		}

		// Fallback to inline base64/data_url fields inside JSON responses
		if b64Str := stringField(v, "image_base64", "audio_base64", "video_base64", "screenshot_base64", "data_url", "base64"); b64Str != "" {
			return s.saveBase64LogMedia(wfID, b64Str, mimeHint)
		}
	}

	return nil
}

// ResolveLogMedia resolves a previously captured log media token back to a local file path and MIME type.
func (s *RuntimeService) ResolveLogMedia(wfID, mediaID string) (string, string, error) {
	if !isSafeSingleSegment(wfID) || !isSafeSingleSegment(mediaID) || strings.HasSuffix(strings.ToLower(mediaID), ".ref") {
		return "", "", fmt.Errorf("invalid media identifier")
	}

	dir := s.workflowMediaDir(wfID)

	// 1. Direct cached binary file (captured from base64)
	directPath := filepath.Join(dir, mediaID)
	if info, err := os.Stat(directPath); err == nil && !info.IsDir() {
		_, mimeType := classifyMediaByExt(filepath.Ext(mediaID))
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		return directPath, mimeType, nil
	}

	// 2. Reference file pointing to a registered local path (e.g. output_path)
	baseID := strings.TrimSuffix(mediaID, filepath.Ext(mediaID))
	if !isSafeSingleSegment(baseID) {
		return "", "", fmt.Errorf("media not found")
	}
	refPath := filepath.Join(dir, baseID+".ref")
	refBytes, err := os.ReadFile(refPath)
	if err != nil {
		return "", "", fmt.Errorf("media not found")
	}

	var ref logMediaRef
	if err := json.Unmarshal(refBytes, &ref); err != nil || strings.TrimSpace(ref.Path) == "" {
		return "", "", fmt.Errorf("invalid media reference")
	}

	info, err := os.Stat(ref.Path)
	if err != nil || info.IsDir() {
		return "", "", fmt.Errorf("referenced media file no longer exists")
	}

	mimeType := strings.TrimSpace(ref.Mime)
	if mimeType == "" {
		_, mimeType = classifyMediaByExt(filepath.Ext(ref.Path))
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	return ref.Path, mimeType, nil
}

func (s *RuntimeService) saveBase64LogMedia(wfID, raw, mimeHint string) *LogMedia {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}

	// Strip optional data:<mime>;base64, prefix
	if idx := strings.Index(trimmed, ","); idx != -1 && strings.HasPrefix(strings.ToLower(trimmed[:idx]), "data:") {
		meta := trimmed[5:idx]
		if semi := strings.Index(meta, ";"); semi != -1 {
			if extracted := strings.TrimSpace(meta[:semi]); extracted != "" {
				mimeHint = extracted
			}
		}
		trimmed = strings.TrimSpace(trimmed[idx+1:])
	}

	// Quick upper bound check before decoding
	if len(trimmed) > (maxInlineMediaBytes*4)/3+16 {
		return nil
	}

	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(trimmed)
		if err != nil {
			return nil
		}
	}
	if len(decoded) == 0 || len(decoded) > maxInlineMediaBytes {
		return nil
	}

	mimeType := resolveDetectedMIME(decoded, mimeHint)
	kind, ext := classifyMediaByMIME(mimeType)
	if kind == "" {
		return nil
	}

	dir := s.workflowMediaDir(wfID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}

	fileName := randomMediaID() + ext
	targetPath := filepath.Join(dir, fileName)
	if err := os.WriteFile(targetPath, decoded, 0o644); err != nil {
		return nil
	}

	return &LogMedia{
		Kind: kind,
		Mime: mimeType,
		URL:  fmt.Sprintf("/api/workflows/%s/media/%s", url.PathEscape(wfID), url.PathEscape(fileName)),
		Name: fileName,
	}
}

func (s *RuntimeService) registerLocalFileMedia(wfID, rawPath, mimeHint string) *LogMedia {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return nil
	}

	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return nil
	}

	ext := strings.ToLower(filepath.Ext(p))
	kind, extMime := classifyMediaByExt(ext)
	if kind == "" && mimeHint != "" {
		kind, _ = classifyMediaByMIME(mimeHint)
	}
	if kind == "" {
		return nil
	}

	mimeType := strings.TrimSpace(mimeHint)
	if mimeType == "" {
		mimeType = extMime
	}

	absPath, err := filepath.Abs(p)
	if err != nil {
		absPath = p
	}

	dir := s.workflowMediaDir(wfID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil
	}

	id := randomMediaID()
	refBytes, err := json.Marshal(logMediaRef{Path: absPath, Mime: mimeType})
	if err != nil {
		return nil
	}
	if err := os.WriteFile(filepath.Join(dir, id+".ref"), refBytes, 0o644); err != nil {
		return nil
	}

	mediaToken := id + ext
	return &LogMedia{
		Kind: kind,
		Mime: mimeType,
		URL:  fmt.Sprintf("/api/workflows/%s/media/%s", url.PathEscape(wfID), url.PathEscape(mediaToken)),
		Name: filepath.Base(absPath),
		Path: absPath,
	}
}

func stringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			if s, ok := raw.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return ""
}

func resolveDetectedMIME(data []byte, hint string) string {
	h := normalizeMIME(hint)
	if kind, _ := classifyMediaByMIME(h); kind != "" {
		return h
	}
	detected := normalizeMIME(http.DetectContentType(data))
	if kind, _ := classifyMediaByMIME(detected); kind != "" {
		return detected
	}
	return h
}

func normalizeMIME(m string) string {
	m = strings.ToLower(strings.TrimSpace(m))
	if semi := strings.Index(m, ";"); semi != -1 {
		m = strings.TrimSpace(m[:semi])
	}
	return m
}

func classifyMediaByMIME(mimeType string) (kind string, ext string) {
	switch normalizeMIME(mimeType) {
	case "image/png":
		return "image", ".png"
	case "image/jpeg", "image/jpg":
		return "image", ".jpg"
	case "image/webp":
		return "image", ".webp"
	case "image/gif":
		return "image", ".gif"
	case "image/svg+xml":
		return "image", ".svg"
	case "image/bmp":
		return "image", ".bmp"
	case "video/mp4":
		return "video", ".mp4"
	case "video/webm":
		return "video", ".webm"
	case "video/quicktime":
		return "video", ".mov"
	case "audio/mpeg", "audio/mp3":
		return "audio", ".mp3"
	case "audio/wav", "audio/x-wav", "audio/wave":
		return "audio", ".wav"
	case "audio/ogg":
		return "audio", ".ogg"
	case "audio/mp4", "audio/m4a", "audio/x-m4a":
		return "audio", ".m4a"
	case "audio/flac":
		return "audio", ".flac"
	case "application/pdf":
		return "pdf", ".pdf"
	case "text/csv", "application/csv":
		return "csv", ".csv"
	default:
		return "", ""
	}
}

func classifyMediaByExt(ext string) (kind string, mimeType string) {
	switch strings.ToLower(strings.TrimSpace(ext)) {
	case ".png":
		return "image", "image/png"
	case ".jpg", ".jpeg":
		return "image", "image/jpeg"
	case ".webp":
		return "image", "image/webp"
	case ".gif":
		return "image", "image/gif"
	case ".svg":
		return "image", "image/svg+xml"
	case ".bmp":
		return "image", "image/bmp"
	case ".mp4", ".m4v":
		return "video", "video/mp4"
	case ".webm":
		return "video", "video/webm"
	case ".mov":
		return "video", "video/quicktime"
	case ".mp3":
		return "audio", "audio/mpeg"
	case ".wav":
		return "audio", "audio/wav"
	case ".ogg":
		return "audio", "audio/ogg"
	case ".m4a":
		return "audio", "audio/mp4"
	case ".flac":
		return "audio", "audio/flac"
	case ".pdf":
		return "pdf", "application/pdf"
	case ".csv":
		return "csv", "text/csv; charset=utf-8"
	default:
		return "", ""
	}
}

func safePathSegment(s string) string {
	s = strings.TrimSpace(s)
	if !isSafeSingleSegment(s) {
		return "invalid"
	}
	return s
}

func isSafeSingleSegment(s string) bool {
	if s == "." || !filepath.IsLocal(s) {
		return false
	}
	if strings.ContainsAny(s, "/\\\x00") || strings.Contains(s, "..") {
		return false
	}
	return true
}

func randomMediaID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "media"
	}
	return hex.EncodeToString(buf)
}
