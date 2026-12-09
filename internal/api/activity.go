package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"jxivideo/internal/store"
)

// GET /api/admin/activity
func (s *Server) handleAdminActivity(w http.ResponseWriter, r *http.Request) {
	days := queryInt(r, "days", 1)
	if days < 1 {
		days = 1
	}
	if days > 90 {
		days = 90
	}
	limit := queryInt(r, "limit", 40)
	if limit < 1 {
		limit = 40
	}
	if limit > 200 {
		limit = 200
	}
	offset := queryInt(r, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	f := store.ActivityFilter{
		Since:    time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix(),
		Days:     days,
		Username: strings.TrimSpace(r.URL.Query().Get("user")),
		IP:       strings.TrimSpace(r.URL.Query().Get("ip")),
		Action:   strings.TrimSpace(r.URL.Query().Get("action")),
		Slug:     strings.TrimSpace(r.URL.Query().Get("slug")),
		Query:    strings.TrimSpace(r.URL.Query().Get("q")),
		Limit:    limit,
		Offset:   offset,
	}
	items, total, err := s.st.ListActivity(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取行为记录失败")
		return
	}
	writeOK(w, map[string]any{
		"items":   items,
		"total":   total,
		"days":    days,
		"summary": s.st.ActivitySummary(f),
	})
}

// GET /api/admin/assets
func (s *Server) handleAdminAssets(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	if kind != "voice" && kind != "render" {
		kind = "all"
	}
	limit := queryInt(r, "limit", 50)
	offset := queryInt(r, "offset", 0)
	items, total, summary, err := s.st.ListLocalAssets(kind, r.URL.Query().Get("q"), limit, offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取本地文件记录失败")
		return
	}
	writeOK(w, map[string]any{"items": items, "total": total, "summary": summary})
}

// GET /api/admin/assets/audio?type=voice|render&id=1&download=1
func (s *Server) handleAdminAssetAudio(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if id <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "缺少文件 ID")
		return
	}
	switch kind {
	case "voice":
		v, err := s.st.GetVoice(id)
		if err != nil {
			writeErr(w, http.StatusNotFound, "not_found", "音色样本不存在")
			return
		}
		data, mime, err := s.st.VoiceAudio(id)
		if err != nil || len(data) == 0 {
			writeErr(w, http.StatusNotFound, "not_found", "音色样本不存在")
			return
		}
		serveAudio(w, r, data, mime, safeFilename(v.Name)+extForMime(mime))
	case "render":
		render, data, err := s.st.RenderByID(id)
		if err != nil || len(data) == 0 {
			writeErr(w, http.StatusNotFound, "not_found", "合成音频不存在")
			return
		}
		ext := "." + strings.TrimPrefix(strings.ToLower(render.Format), ".")
		if ext == "." {
			ext = ".wav"
		}
		serveAudio(w, r, data, "audio/"+render.Format, renderBaseName(render)+ext)
	default:
		writeErr(w, http.StatusBadRequest, "bad_request", "文件类型必须是 voice 或 render")
	}
}

// POST /api/admin/assets/delete
func (s *Server) handleAdminAssetsDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type string  `json:"type"`
		IDs  []int64 `json:"ids"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 500 {
		writeErr(w, http.StatusBadRequest, "bad_request", "请选择要删除的文件")
		return
	}
	var deleted int64
	var err error
	switch strings.ToLower(req.Type) {
	case "voice":
		deleted, err = s.st.DeleteVoices(req.IDs, "")
	case "render":
		deleted, err = s.st.DeleteRenders(req.IDs, "")
	default:
		writeErr(w, http.StatusBadRequest, "bad_request", "文件类型必须是 voice 或 render")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "删除失败")
		return
	}
	noteAction(r, "asset_delete")
	noteTarget(r, req.Type+": "+strconv.Itoa(len(req.IDs))+" 个文件")
	writeOK(w, map[string]any{"deleted": deleted})
}

// GET /api/admin/blocklist
func (s *Server) handleAdminBlocklist(w http.ResponseWriter, r *http.Request) {
	items, err := s.st.ListBlocklist()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "读取黑名单失败")
		return
	}
	activeIP, activeUser := 0, 0
	for _, it := range items {
		if !it.Active {
			continue
		}
		if it.Kind == "ip" {
			activeIP++
		} else if it.Kind == "user" {
			activeUser++
		}
	}
	writeOK(w, map[string]any{"items": items, "activeIp": activeIP, "activeUser": activeUser})
}

// POST /api/admin/blocklist
func (s *Server) handleAdminBlockAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind      string `json:"kind"`
		Value     string `json:"value"`
		Reason    string `json:"reason"`
		ExpiresAt int64  `json:"expiresAt"`
	}
	if err := readJSON(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	me, _ := s.currentUser(r)
	createdBy := "admin"
	if me.Username != "" {
		createdBy = me.Username
	}
	if err := s.st.AddBlockEntry(req.Kind, req.Value, req.Reason, createdBy, req.ExpiresAt); err != nil {
		writeErr(w, http.StatusBadRequest, "block_failed", err.Error())
		return
	}
	noteAction(r, "block_add")
	noteTarget(r, req.Kind+":"+strings.TrimSpace(req.Value))
	writeOK(w, map[string]any{"ok": true})
}

// DELETE /api/admin/blocklist/{id}
func (s *Server) handleAdminBlockDelete(w http.ResponseWriter, r *http.Request) {
	id := pathID(r)
	if err := s.st.DeleteBlockEntry(id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "not_found", "黑名单条目不存在")
			return
		}
		writeErr(w, http.StatusInternalServerError, "db", "解除失败")
		return
	}
	noteAction(r, "block_remove")
	noteTarget(r, "黑名单条目 #"+strconv.FormatInt(id, 10))
	writeOK(w, map[string]any{"ok": true})
}
