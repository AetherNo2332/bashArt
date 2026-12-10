package legacymedia

import (
	"mime"
	"mime/multipart"
	"net/textproto"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/provider"
)

func withSystemPrompt(config generation.Config, prompt string) string {
	system := strings.TrimSpace(config.SystemPrompt)
	if system == "" {
		return prompt
	}
	return system + "\n\n" + prompt
}
func mediaBytes(media generation.Media) ([]byte, string, error) {
	value := media.DataURL
	if value == "" {
		value = media.URL
	}
	return provider.DecodeDataURLMedia(value, media.Type)
}
func writeField(writer *multipart.Writer, key, value string) { _ = writer.WriteField(key, value) }
func writeMediaPart(writer *multipart.Writer, field string, media generation.Media) error {
	raw, mimeType, err := mediaBytes(media)
	if err != nil {
		return err
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": field, "filename": provider.ProviderMediaFilename(media.ID, mimeType)}))
	header.Set("Content-Type", mimeType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	_, err = part.Write(raw)
	return err
}
