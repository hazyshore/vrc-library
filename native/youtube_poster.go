package main

import (
	"context"
	"io"
	"net/http"
	"time"
)

// 商店只提供视频 ID，绝不接受客户端指定的目标地址、跳转或登录凭据。
func (lib *library) handleYouTubePoster(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if r.Method != http.MethodGet || !currentUser(r).can(permBooth) || !youtubeID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://i.ytimg.com/vi/"+id+"/hqdefault.jpg", nil)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	network := boothNet
	if network.managedOn.Load() {
		network = network.managed
	}
	res, err := network.RoundTrip(req)
	if err != nil {
		http.Error(w, "视频封面暂不可用", http.StatusBadGateway)
		return
	}
	defer res.Body.Close()
	const limit = 2 << 20
	if res.StatusCode != http.StatusOK || res.ContentLength > limit {
		http.NotFound(w, r)
		return
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	mime := http.DetectContentType(data)
	if err != nil || len(data) > limit || (mime != "image/jpeg" && mime != "image/webp" && mime != "image/png") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(data)
}
