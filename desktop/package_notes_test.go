package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageRecommendationsWithoutRepositoryCache(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	w := httptest.NewRecorder()
	handlePackageAPI(w, httptest.NewRequest(http.MethodGet, "/api/packages", nil))
	var response struct {
		Packages        []availablePackage
		Recommendations map[string][]recommendedPackage
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || w.Code != http.StatusOK || len(response.Packages) != 0 {
		t.Fatalf("package catalog: status %d, response %s", w.Code, w.Body.String())
	}
	for kind, count := range map[string]int{"avatars": 5, "worlds": 2} {
		packages := response.Recommendations[kind]
		if len(packages) != count {
			t.Fatalf("%s recommendations = %d, want %d", kind, len(packages), count)
		}
		seen := map[string]bool{}
		for _, pkg := range packages {
			if seen[pkg.Name] || pkg.DisplayName == "" || pkg.Summary == "" || pkg.Repo == "" || packageWebURL(pkg.DocumentationURL) == "" {
				t.Errorf("%s: invalid recommendation %+v", kind, pkg)
			}
			seen[pkg.Name] = true
		}
	}
}

func TestPackagePresentationDocumentation(t *testing.T) {
	for _, tc := range []struct {
		name, documentation, download, want string
	}{
		{"jp.lilxyzw.liltoon", "https://example.org/versioned-guide", "", "https://example.org/versioned-guide"},
		{"jp.lilxyzw.liltoon", "javascript:alert(1)", "", "https://lilxyzw.github.io/lilToon/"},
		{"com.example.tool", "", "https://github.com/example/tool/releases/download/v1/tool.zip?token=secret", "https://github.com/example/tool"},
		{"com.example.tool", "file:///tmp/readme", "https://example.org/tool.zip", ""},
		{"com.example.tool", "https://user:password@example.org/docs", "", ""},
	} {
		info := (packageManifestInfo{DocumentationURL: tc.documentation, URL: tc.download}).presentation(tc.name)
		if info.DocumentationURL != tc.want {
			t.Errorf("%s: documentation = %q, want %q", tc.name, info.DocumentationURL, tc.want)
		}
	}
}

func TestProjectAndRepositoryPackageNotes(t *testing.T) {
	path := t.TempDir()
	dir := filepath.Join(path, "Packages", "com.example.tool")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{
		"name": "com.example.tool",
		"displayName": "Local Tool",
		"description": "Original description",
		"documentationUrl": "https://example.org/local-guide"
	}`), 0644); err != nil {
		t.Fatal(err)
	}
	p := unityProject{Path: path, Packages: []projectPackage{
		{Name: "com.example.tool", Installed: "1.0.0"},
		{Name: "jp.lilxyzw.liltoon", Installed: "2.0.0"},
	}}
	loadProjectPackageNotes(&p)
	if pkg := p.Packages[0]; pkg.DisplayName != "Local Tool" || pkg.Description != "Original description" ||
		pkg.DocumentationURL != "https://example.org/local-guide" || pkg.Summary != "" {
		t.Fatalf("local package presentation = %+v", pkg)
	}
	if pkg := p.Packages[1]; pkg.Summary == "" || pkg.DocumentationURL == "" {
		t.Fatalf("built-in package presentation = %+v", pkg)
	}

	t.Setenv("LOCALAPPDATA", path)
	repos := filepath.Join(path, "VRChatCreatorCompanion", "Repos")
	if err := os.MkdirAll(repos, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repos, "test.json"), []byte(`{"repo":{"packages":{"jp.lilxyzw.liltoon":{"versions":{"2.0.0":{
		"displayName": "lilToon",
		"description": "Toon shader",
		"documentationUrl": "https://example.org/repo-guide"
	}}}}}}`), 0644); err != nil {
		t.Fatal(err)
	}
	pkgs, err := availablePackages(false)
	if err != nil || len(pkgs) != 1 {
		t.Fatalf("available packages = %+v, %v", pkgs, err)
	}
	if pkg := pkgs[0]; pkg.DisplayName != "lilToon" || pkg.Description != "Toon shader" ||
		pkg.DocumentationURL != "https://example.org/repo-guide" || pkg.Summary == "" {
		t.Fatalf("repository package presentation = %+v", pkg)
	}
}
