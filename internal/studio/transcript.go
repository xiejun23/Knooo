package studio

import (
	"net/http"
	"strconv"

	"github.com/xiejun23/Knooo/internal/sessions"
)

const transcriptWindowSize = 80

func (a *app) transcript(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	item, revision, ok := a.sessionWithRevision(query.Get("id"))
	if !ok {
		http.Error(w, "会话暂不可用，请刷新来源", http.StatusNotFound)
		return
	}
	if expected := query.Get("revision"); expected != "" && expected != revision {
		http.Error(w, "会话原文已更新，请重新加载。", http.StatusConflict)
		return
	}
	offset := -1
	if raw := query.Get("offset"); raw != "" {
		var err error
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 {
			http.Error(w, "消息位置无效", http.StatusBadRequest)
			return
		}
	}
	anchor := query.Get("anchor")
	start, messages, original, err := item.ReadMessageWindow(r.Context(), anchor, offset, transcriptWindowSize)
	if err != nil {
		http.Error(w, "无法读取会话原文", http.StatusInternalServerError)
		return
	}
	total := item.MessageCount()
	item.Messages = messages
	version := query.Get("evidenceVersion")
	jsonReply(w, struct {
		Session     sessions.Session `json:"session"`
		Start       int              `json:"start"`
		Total       int              `json:"total"`
		Revision    string           `json:"revision"`
		StaleAnchor bool             `json:"staleAnchor"`
	}{
		Session: item, Start: start, Total: total, Revision: revision,
		StaleAnchor: anchor != "" && (original == nil || version != "" && messageEvidenceVersion(*original) != version),
	})
}
