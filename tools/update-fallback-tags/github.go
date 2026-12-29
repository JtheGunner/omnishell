package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxFileSize bounds a file read from an upstream repository.
const maxFileSize = 1 << 20

// Releases looks up what GitHub knows about an upstream release.
// Injectable so tests need no network.
type Releases interface {
	// AssetDigests returns asset file name -> lowercase hex sha256 for the
	// release of tag in repo. Assets without a sha256 digest are omitted.
	AssetDigests(repo, tag string) (map[string]string, error)
	// File returns the content of the file at path in repo at tag.
	File(repo, tag, path string) ([]byte, error)
}

type githubReleases struct {
	client  *http.Client
	apiBase string
	token   string
}

func newGitHubReleases(token string) githubReleases {
	return githubReleases{client: &http.Client{Timeout: time.Minute}, apiBase: "https://api.github.com", token: token}
}

func (g githubReleases) AssetDigests(repo, tag string) (map[string]string, error) {
	endpoint := "/releases/tags/" + url.PathEscape(tag)
	resp, err := g.get(repo, endpoint, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var body struct {
		Assets []struct {
			Name   string  `json:"name"`
			Digest *string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("decode %s%s: %w", repo, endpoint, err)
	}
	digests := map[string]string{}
	for _, a := range body.Assets {
		if a.Digest == nil {
			continue
		}
		if hexSum, ok := strings.CutPrefix(*a.Digest, "sha256:"); ok {
			digests[a.Name] = strings.ToLower(hexSum)
		}
	}
	return digests, nil
}

func (g githubReleases) File(repo, tag, path string) ([]byte, error) {
	endpoint := (&url.URL{Path: "/contents/" + path}).EscapedPath() + "?ref=" + url.QueryEscape(tag)
	resp, err := g.get(repo, endpoint, "application/vnd.github.raw+json")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, maxFileSize)
	}
	return data, nil
}

// get requests an API endpoint below the repository. The caller closes the body
// of the response, which always has status 200.
func (g githubReleases) get(repo, endpoint, accept string) (*http.Response, error) {
	slug, ok := strings.CutPrefix(repo, "https://github.com/")
	slug = strings.TrimSuffix(strings.TrimSuffix(slug, "/"), ".git")
	if !ok || strings.Count(slug, "/") != 1 {
		return nil, fmt.Errorf("%s is not a GitHub repository", repo)
	}
	target := g.apiBase + "/repos/" + slug + endpoint
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", target, resp.Status)
	}
	return resp, nil
}
