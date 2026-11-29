package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHelpDocsAreAvailableWithoutSigningIn(t *testing.T) {
	lib := &library{accounts: &accountStore{}}
	handler := lib.routes()
	for _, doc := range []struct{ path, heading, crossLink string }{
		{"/docs/qq-robot.md", "QQ 机器人接入", "bot-api.md"},
		{"/docs/bot-api.md", "机器人 HTTP API", "qq-robot.md"},
		{"/docs/robot-integrations.md", "机器人接入指南", "bot-api.md"},
		{"/docs/usage-notice.md", "使用边界与免责声明", "https://opensource.org/license/mit"},
	} {
		t.Run(doc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", doc.path, nil))
			if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("documentation without a session: %d, %v", w.Code, w.Header())
			}
			if !strings.Contains(w.Body.String(), "<h1>"+doc.heading+"</h1>") ||
				!strings.Contains(w.Body.String(), `href="`+doc.crossLink+`"`) {
				t.Fatal("expected the rendered heading and documentation link")
			}
		})
	}
}
