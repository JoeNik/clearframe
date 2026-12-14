package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"jxivideo/internal/tts"
)

// handleAdminTTSModels 在线同步供应商模型与价格，仅用于后台展示。
// MiMo 走 OpenAI 兼容的 /models；FishAudio 解析官方 Markdown 价格表。
func (s *Server) handleAdminTTSModels(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	switch provider {
	case "fish":
		writeOK(w, tts.FetchFishModelCatalog(ctx))
	case "mimo":
		cfg := s.st.Settings().TTS
		cat, err := tts.FetchMimoModelCatalog(ctx, cfg.BaseURL, cfg.APIKey)
		if err != nil {
			writeErr(w, http.StatusBadGateway, "models_failed", err.Error())
			return
		}
		writeOK(w, cat)
	default:
		writeErr(w, http.StatusBadRequest, "bad_provider", "请选择 MiMo 或 FishAudio")
	}
}
