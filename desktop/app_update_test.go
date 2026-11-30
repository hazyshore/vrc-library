package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDesktopAppUpdateFallback(t *testing.T) {
	var requests []string
	client := &http.Client{Transport: sdkMirrorTransport(func(r *http.Request) (*http.Response, error) {
		requests = append(requests, r.URL.String())
		status, body := http.StatusNotFound, "not found"
		if r.URL.String() == desktopGitHubFeed {
			status, body = http.StatusOK, `{"desktop":{"version":"1.0.0"}}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	version, err := fetchDesktopUpdateVersion(context.Background(), client)
	if err != nil || version != "1.0.0" || len(requests) != 2 || requests[0] != desktopOfficialFeed || requests[1] != desktopGitHubFeed {
		t.Fatalf("fallback requests %v: %q, %v", requests, version, err)
	}
}
