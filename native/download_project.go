package main

import (
	"path"
	"strings"
)

// Track each Unity project independently, including archives with an enclosing directory.
type projectEvidence struct {
	settings, manifest, assets, avatar, world, prefab, scene, udon, fx, tracking, gestures bool
	roots, models                                                                          map[string]bool
}

func downloadProject(names []string, unityPackage bool) string {
	projects := map[string]*projectEvidence{}
	matcher := newMatcher(nil, defaultAliases)
	for _, raw := range names {
		name := strings.ToLower(strings.Trim(strings.ReplaceAll(raw, "\\", "/"), "/"))
		prefix := "/" + name
		cut := len(prefix)
		for _, anchor := range []string{"/assets/", "/projectsettings/", "/packages/", "/library/packagecache/"} {
			if i := strings.Index(prefix, anchor); i >= 0 && i < cut {
				cut = i
			}
		}
		if cut == len(prefix) {
			continue
		}
		root, rel := prefix[:cut], prefix[cut+1:]
		e := projects[root]
		if e == nil {
			e = &projectEvidence{roots: map[string]bool{}, models: map[string]bool{}}
			projects[root] = e
		}
		switch {
		case rel == "projectsettings/projectversion.txt":
			e.settings = true
		case rel == "packages/manifest.json":
			e.manifest = true
		case strings.HasPrefix(rel, "packages/com.vrchat.avatars/") || strings.HasPrefix(rel, "library/packagecache/com.vrchat.avatars@"):
			e.avatar = true
		case strings.HasPrefix(rel, "packages/com.vrchat.worlds/") || strings.HasPrefix(rel, "library/packagecache/com.vrchat.worlds@"):
			e.world = true
		case strings.HasPrefix(rel, "assets/"):
			e.assets = true
			e.prefab = e.prefab || path.Ext(rel) == ".prefab"
			e.udon = e.udon || strings.Contains(rel, "/udonsharp/") || strings.Contains(rel, "/udon/")
			e.scene = e.scene || path.Ext(rel) == ".unity"
			e.avatar = e.avatar || strings.Contains(rel, "vrcavatardescriptor") || strings.Contains(rel, "/vrcsdk/sdk3a/")
			e.world = e.world || strings.Contains(rel, "vrcscenedescriptor") || strings.Contains(rel, "/vrcsdk/sdk3w/")
			if unityPackage || !(e.avatar || e.world) {
				component, _, _ := strings.Cut(rel[len("assets/"):], "/")
				if len(e.roots) < 5 {
					e.roots[component] = true
				}
				e.fx = e.fx || strings.Contains(rel, "/fx/") || strings.Contains(rel, "/zzz_generatedassets/") || strings.Contains(rel, "/vrcfury/")
				e.tracking = e.tracking || strings.Contains(rel, "facial_tracking") || strings.Contains(rel, "expressionparameters") || strings.Contains(rel, "expressionmenu")
				e.gestures = e.gestures || strings.Contains(rel, "goloco") || strings.Contains(rel, "gogoloco") || strings.Contains(rel, "emotecollector")
				if len(e.models) == 0 {
					matcher.find(component, e.models)
					if unityPackage {
						matcher.find(rel, e.models)
					}
				}
			}
		}
	}
	votes := map[string]bool{}
	for _, e := range projects {
		project := e.assets && (e.settings || e.manifest)
		if !unityPackage && !project {
			continue
		}
		avatar := e.avatar && (project || e.prefab) || len(e.roots) >= 3 && len(e.models) > 0 && (e.fx && e.gestures || e.tracking && e.gestures || e.fx && e.tracking)
		suffix := ""
		if unityPackage {
			suffix = "资源包"
		}
		switch {
		case avatar && !e.world:
			votes["Unity 模型工程"+suffix] = true
		case (e.world && (project || e.scene) || e.udon && e.scene) && !avatar:
			votes["Unity 世界工程"+suffix] = true
		case project:
			votes["Unity 工程（类型待确认）"] = true
		}
	}
	if len(votes) == 1 {
		for typ := range votes {
			return typ
		}
	}
	if len(votes) > 1 {
		return "包含多个 Unity 工程，类型待确认"
	}
	return ""
}
