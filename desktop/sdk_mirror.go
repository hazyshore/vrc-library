package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const sdkBasePackage = "com.vrchat.base"

type sdkMirrorPackage struct {
	URL          string            `json:"url"`
	SHA256       string            `json:"zipSHA256"`
	Unity        string            `json:"unity"`
	Dependencies map[string]string `json:"vpmDependencies"`
}

type sdkMirrorIndex struct {
	Repo struct {
		Packages map[string]struct {
			Versions map[string]sdkMirrorPackage `json:"versions"`
		} `json:"packages"`
	} `json:"repo"`
}

var sdkMirrorClient = &http.Client{Timeout: 45 * time.Second}

func projectPackageOp(ctx context.Context, run vrcGetRunner, args []string, project, name, version string, pre bool) ([]byte, bool, error) {
	if isProjectSDK(name) && args[0] != "remove" && prepareSDKMirror(ctx, sdkMirrorClient, vccSettingsPath(), project, args[0], name, version, pre) {
		// Keep the repository snapshot used to pick the ZIP. vrc-get still resolves
		// and installs the packages, using its normal verified ZIP cache.
		noUpdate := append(args[:len(args):len(args)], "--no-update")
		out, err := run(ctx, 10*time.Minute, noUpdate...)
		return out, false, err
	}
	return packageOp(ctx, run, args)
}

func prepareSDKMirror(ctx context.Context, client *http.Client, settingsPath, project, op, name, version string, pre bool) bool {
	var settings struct {
		UserRepos []struct{ URL, LocalPath string } `json:"userRepos"`
	}
	data, err := os.ReadFile(settingsPath)
	if err != nil || json.Unmarshal(data, &settings) != nil {
		return false
	}
	var index sdkMirrorIndex
	for _, repo := range settings.UserRepos {
		if strings.TrimRight(repo.URL, "/") == officialMirrorRepo {
			data, err = os.ReadFile(repo.LocalPath)
			if err != nil || json.Unmarshal(data, &index) != nil {
				return false
			}
			break
		}
	}
	versions := index.Repo.Packages[name].Versions
	if len(versions) == 0 {
		return false
	}

	var manifest struct {
		Locked map[string]struct{ Version string } `json:"locked"`
	}
	if data, err = os.ReadFile(filepath.Join(project, "Packages", "vpm-manifest.json")); err == nil {
		_ = json.Unmarshal(data, &manifest)
	}
	if op == "reinstall" {
		version = manifest.Locked[name].Version
		if version == "" {
			return false
		}
	} else if version == "" {
		unity, _ := projectUnityVersion(project)
		release := unityRelease.FindStringSubmatch(unity)
		if release == nil {
			return false
		}
		for candidate, pkg := range versions {
			if (!pre && isPrerelease(candidate)) || pkg.Unity != release[1] {
				continue
			}
			if version == "" || newerVersion(candidate, version) {
				version = candidate
			}
		}
	}
	pkg, found := versions[version]
	if !found {
		return false
	}
	cache := filepath.Join(filepath.Dir(settingsPath), "Repos")
	if !cacheSDKMirrorZIP(ctx, client, cache, name, version, pkg) {
		return false
	}
	if base := pkg.Dependencies[sdkBasePackage]; op != "reinstall" && base != "" && base != manifest.Locked[sdkBasePackage].Version {
		cacheSDKMirrorZIP(ctx, client, cache, sdkBasePackage, base, index.Repo.Packages[sdkBasePackage].Versions[base])
	}
	return true
}

func cacheSDKMirrorZIP(ctx context.Context, client *http.Client, cache, name, version string, pkg sdkMirrorPackage) bool {
	expected, err := hex.DecodeString(pkg.SHA256)
	if err != nil || len(expected) != sha256.Size || !isProjectSDK(name) || !packageVersion.MatchString(version) {
		return false
	}
	filename := name + "-" + version + ".zip"
	if pkg.URL != "https://vpm.hazyshore.com/packages/official/"+name+"/"+version+"/"+filename {
		return false
	}
	target := filepath.Join(cache, name, "vrc-get-"+filename)
	hashFile := target + ".sha256"
	hash := strings.ToLower(pkg.SHA256)
	if sidecar, err := os.ReadFile(hashFile); err == nil && strings.HasPrefix(strings.ToLower(string(sidecar)), hash) {
		if file, err := os.Open(target); err == nil {
			digest := sha256.New()
			_, err = io.Copy(digest, file)
			file.Close()
			if err == nil && hex.EncodeToString(digest.Sum(nil)) == hash {
				return true
			}
		}
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, pkg.URL, nil)
	if err != nil {
		return false
	}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || os.MkdirAll(filepath.Dir(target), 0o755) != nil {
		return false
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".sdk-mirror-*")
	if err != nil {
		return false
	}
	defer os.Remove(tmp.Name())
	digest := sha256.New()
	const maxZIP = 256 << 20
	size, copyErr := io.Copy(io.MultiWriter(tmp, digest), io.LimitReader(response.Body, maxZIP+1))
	if errors.Join(copyErr, tmp.Close()) != nil || size > maxZIP || hex.EncodeToString(digest.Sum(nil)) != hash {
		return false
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return false
	}
	return writeFileAtomic(hashFile, []byte(hash+"  "+filepath.Base(target)+"\n")) == nil
}
