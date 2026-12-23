package ci

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
)

// Release is one of the repository's releases on GitHub.
type publishedRelease struct {
	Tag        string           `json:"tag_name"`
	URL        string           `json:"html_url"`
	Draft      bool             `json:"draft"`
	Prerelease bool             `json:"prerelease"`
	Assets     []publishedAsset `json:"assets"`
}

// Asset is a file of a release.
type publishedAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

// API is GitHub's API, where Fetch reads the releases.
var releasesAPI = "https://api.github.com"

// Fetch reads every release of a GitHub repository, such as owner/monorepo,
// with token if it isn't "".
func fetchReleases(ctx context.Context, repo, token string) ([]publishedRelease, error) {
	var all []publishedRelease
	next := fmt.Sprintf("%s/repos/%s/releases?per_page=100", releasesAPI, repo)
	for next != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("could not read %s's releases from GitHub: %v", repo, err)
		}
		var page []publishedRelease
		err = json.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("could not read %s's releases from GitHub: %s", repo, resp.Status)
		}
		if err != nil {
			return nil, fmt.Errorf("could not read %s's releases from GitHub: %v", repo, err)
		}
		all = append(all, page...)
		next = nextPage(resp.Header.Get("Link"))
	}
	return all, nil
}

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

func nextPage(header string) string {
	if m := nextLink.FindStringSubmatch(header); m != nil {
		return m[1]
	}
	return ""
}
