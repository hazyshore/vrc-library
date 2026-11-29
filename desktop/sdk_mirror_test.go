package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type sdkMirrorTransport func(*http.Request) (*http.Response, error)

func (f sdkMirrorTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPrepareSDKMirror(t *testing.T) {
	const avatar = "com.vrchat.avatars"
	const current, older = "3.10.6", "3.10.5"
	for _, tc := range []struct {
		name, op, version, manifest string
		unregistered, badZIP        bool
		want                        []string
	}{
		{name: "install after removal", op: "install", want: []string{avatar + "-" + current, sdkBasePackage + "-" + current}},
		{name: "reinstall locked version", op: "reinstall", manifest: `{"locked":{"com.vrchat.avatars":{"version":"3.10.5"}}}`, want: []string{avatar + "-" + older}},
		{name: "install exact version", op: "install", version: older, want: []string{avatar + "-" + older, sdkBasePackage + "-" + older}},
		{name: "reuse installed Base version", op: "install", manifest: `{"locked":{"com.vrchat.base":{"version":"3.10.6"}}}`, want: []string{avatar + "-" + current}},
		{name: "version missing from mirror", op: "install", version: "3.4.2"},
		{name: "unregistered mirror", op: "install", unregistered: true},
		{name: "wrong hash", op: "install", badZIP: true, want: []string{avatar + "-" + current}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			settings := filepath.Join(root, "settings.json")
			mirror := filepath.Join(root, "mirror.json")
			project := aiProject(t, map[string]string{
				"Packages/vpm-manifest.json":         tc.manifest,
				"ProjectSettings/ProjectVersion.txt": "m_EditorVersion: 2022.3.22f1\n",
			})
			write := func(path string, data []byte) {
				t.Helper()
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			repoURL := officialMirrorRepo + "/"
			if tc.unregistered {
				repoURL = "https://example.org/vpm.json"
			}
			write(settings, []byte(fmt.Sprintf(`{"userRepos":[{"url":%q,"localPath":%q}]}`, repoURL, mirror)))
			packages := map[string]any{}
			for _, name := range []string{avatar, sdkBasePackage} {
				versions := map[string]sdkMirrorPackage{}
				for _, version := range []string{older, current} {
					item := name + "-" + version
					pkg := sdkMirrorPackage{
						URL:    "https://vpm.hazyshore.com/packages/official/" + name + "/" + version + "/" + item + ".zip",
						SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(item))),
						Unity:  "2022.3",
					}
					if name == avatar {
						pkg.Dependencies = map[string]string{sdkBasePackage: version}
					}
					versions[version] = pkg
				}
				packages[name] = map[string]any{"versions": versions}
			}
			data, err := json.Marshal(map[string]any{"repo": map[string]any{"packages": packages}})
			if err != nil {
				t.Fatal(err)
			}
			write(mirror, data)
			var requests []string
			client := &http.Client{Transport: sdkMirrorTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "vpm.hazyshore.com" {
					t.Fatalf("unexpected download host %s", r.URL.Host)
				}
				item := strings.TrimSuffix(filepath.Base(r.URL.Path), ".zip")
				requests = append(requests, item)
				if tc.badZIP {
					item = "corrupt"
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(item))}, nil
			})}
			prepare := func() bool {
				return prepareSDKMirror(context.Background(), client, settings, project, tc.op, avatar, tc.version, false)
			}
			wantSuccess := len(tc.want) > 0 && !tc.badZIP
			if got := prepare(); got != wantSuccess || !reflect.DeepEqual(requests, tc.want) {
				t.Fatalf("prepared=%v, requests=%v, want %v, %v", got, requests, wantSuccess, tc.want)
			}
			if wantSuccess {
				if !prepare() || !reflect.DeepEqual(requests, tc.want) {
					t.Fatalf("verified cache should be reused: %v", requests)
				}
			} else if tc.badZIP {
				if _, err := os.Stat(filepath.Join(root, "Repos", avatar, "vrc-get-"+avatar+"-"+current+".zip")); !os.IsNotExist(err) {
					t.Fatalf("unverified download reached package cache: %v", err)
				}
			}
		})
	}
}
