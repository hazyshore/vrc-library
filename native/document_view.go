package main

import (
	"net/http"
	"os"
	"path/filepath"
)

func isPreviewDocument(ext string) bool {
	return ext == ".txt" || ext == ".pdf"
}

// Recheck containment when opening an indexed document, including after a
// file or a parent directory has been replaced since the scan.
func openPreviewDocument(rootPath, file string) (*os.File, error) {
	rel, err := filepath.Rel(rootPath, file)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(rel)
}

func servePreviewDocument(w http.ResponseWriter, r *http.Request, handle *os.File, info os.FileInfo, ext string) {
	const maxTextPreview = 4 << 20
	if ext == ".txt" && info.Size() > maxTextPreview {
		http.Error(w, "TXT 超过 4 MB，请下载原文件查看", http.StatusRequestEntityTooLarge)
		return
	}
	contentType := "text/plain"
	if ext == ".pdf" {
		contentType = "application/pdf"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", info.ModTime(), handle)
}
