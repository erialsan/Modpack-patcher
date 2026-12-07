package github

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Spec identifies a GitHub release (or direct release asset download).
type Spec struct {
	Owner       string
	Repo        string
	Tag         string // "" or "latest" means latest release
	AssetGlob   string // Optional glob pattern for asset selection
	DirectURL   string // Non-empty when URL points directly to /releases/download/...
	DirectName  string
}

// Asset represents a downloadable file attached to a GitHub release.
type Asset struct {
	Name        string
	DownloadURL string
}

// Client fetches and caches GitHub Release assets.
type Client struct {
	HTTP      *http.Client
	CacheDir  string
	NoCache   bool
	Token     string
	UserAgent string
}

// NewClient creates a GitHub fetcher with default cache directory and optional token from env.
func NewClient(cacheDir string, noCache bool) (*Client, error) {
	if cacheDir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			base = os.TempDir()
		}
		cacheDir = filepath.Join(base, "cfpatch")
	}
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		token = os.Getenv("GH_TOKEN")
	}
	return &Client{
		HTTP: &http.Client{
			Timeout: 60 * time.Second,
		},
		CacheDir:  cacheDir,
		NoCache:   noCache,
		Token:     token,
		UserAgent: "cfpatch/0.1",
	}, nil
}

// ParseSpec parses a GitHub repo URL, release tag URL, direct download URL, or owner/repo[@tag] shorthand.
func ParseSpec(rawURL, tagOverride, assetOverride string) (*Spec, error) {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return nil, fmt.Errorf("empty github url/repo")
	}

	spec := &Spec{
		Tag:       strings.TrimSpace(tagOverride),
		AssetGlob: strings.TrimSpace(assetOverride),
	}

	// Handle git@github.com:owner/repo.git
	if strings.HasPrefix(s, "git@github.com:") {
		rest := strings.TrimPrefix(s, "git@github.com:")
		rest = strings.TrimSuffix(rest, ".git")
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		if len(parts) < 2 {
			return nil, fmt.Errorf("invalid github ssh url: %s", rawURL)
		}
		spec.Owner = parts[0]
		spec.Repo = parts[1]
		return spec, nil
	}

	// Handle full http(s) URL
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		u, err := url.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("parse url %s: %w", rawURL, err)
		}
		if !strings.EqualFold(u.Host, "github.com") && !strings.EqualFold(u.Host, "www.github.com") {
			return nil, fmt.Errorf("unsupported git host %q (expected github.com)", u.Host)
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) < 2 {
			return nil, fmt.Errorf("invalid github url %s: missing owner/repo", rawURL)
		}
		spec.Owner = parts[0]
		spec.Repo = strings.TrimSuffix(parts[1], ".git")

		// Check for /releases/tag/<tag> or /releases/download/<tag>/<file>
		if len(parts) >= 4 && parts[2] == "releases" {
			switch parts[3] {
			case "tag":
				if len(parts) >= 5 && spec.Tag == "" {
					decoded, err := url.PathUnescape(strings.Join(parts[4:], "/"))
					if err == nil {
						spec.Tag = decoded
					} else {
						spec.Tag = strings.Join(parts[4:], "/")
					}
				}
			case "download":
				if len(parts) >= 6 {
					tag, _ := url.PathUnescape(parts[4])
					file, _ := url.PathUnescape(parts[len(parts)-1])
					if spec.Tag == "" {
						spec.Tag = tag
					}
					spec.DirectURL = s
					spec.DirectName = file
				}
			}
		}
		return spec, nil
	}

	// Shorthand: owner/repo or owner/repo@tag
	repoPart := s
	if atIdx := strings.Index(s, "@"); atIdx != -1 {
		repoPart = s[:atIdx]
		if spec.Tag == "" {
			spec.Tag = s[atIdx+1:]
		}
	}
	repoPart = strings.TrimSuffix(strings.Trim(repoPart, "/"), ".git")
	parts := strings.Split(repoPart, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, fmt.Errorf("invalid github repo spec %q (expected owner/repo or https://github.com/owner/repo)", rawURL)
	}
	spec.Owner = parts[0]
	spec.Repo = parts[1]
	return spec, nil
}

// ResolveLatestTag resolves the latest release tag via GitHub's non-API redirect.
func (c *Client) ResolveLatestTag(owner, repo string) (string, error) {
	noRedirectClient := &http.Client{
		Timeout: c.HTTP.Timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	target := fmt.Sprintf("https://github.com/%s/%s/releases/latest", owner, repo)
	req, err := http.NewRequest(http.MethodHead, target, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := noRedirectClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("resolve latest release for %s/%s: %w", owner, repo, err)
	}
	resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := resp.Header.Get("Location")
		const marker = "/releases/tag/"
		if idx := strings.Index(loc, marker); idx != -1 {
			rawTag := loc[idx+len(marker):]
			if q := strings.IndexAny(rawTag, "?#"); q != -1 {
				rawTag = rawTag[:q]
			}
			tag, err := url.PathUnescape(rawTag)
			if err != nil {
				tag = rawTag
			}
			if tag != "" {
				return tag, nil
			}
		}
	}
	return "", fmt.Errorf("could not resolve latest release tag for %s/%s (HTTP %d)", owner, repo, resp.StatusCode)
}

// ListAssets lists downloadable assets for a given release tag.
// Uses the GitHub API if a token is configured, otherwise (or on rate limit) scrapes expanded_assets HTML.
func (c *Client) ListAssets(owner, repo, tag string) ([]Asset, error) {
	if c.Token != "" {
		assets, err := c.listAssetsAPI(owner, repo, tag)
		if err == nil && len(assets) > 0 {
			return assets, nil
		}
	}
	return c.listAssetsHTML(owner, repo, tag)
}

func (c *Client) listAssetsAPI(owner, repo, tag string) ([]Asset, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/tags/%s", owner, repo, url.PathEscape(tag))
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api returned HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Assets []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}

	out := make([]Asset, 0, len(payload.Assets))
	for _, a := range payload.Assets {
		out = append(out, Asset{Name: a.Name, DownloadURL: a.BrowserDownloadURL})
	}
	return out, nil
}

func (c *Client) listAssetsHTML(owner, repo, tag string) ([]Asset, error) {
	pageURL := fmt.Sprintf("https://github.com/%s/%s/releases/expanded_assets/%s", owner, repo, url.PathEscape(tag))
	req, err := http.NewRequest(http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch release assets page for %s/%s@%s: %w", owner, repo, tag, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release assets page %s returned HTTP %d", pageURL, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	pattern := fmt.Sprintf(`href="(/(?i:%s)/(?i:%s)/releases/download/[^"]+)"`, regexp.QuoteMeta(owner), regexp.QuoteMeta(repo))
	re := regexp.MustCompile(pattern)
	matches := re.FindAllStringSubmatch(string(body), -1)

	seen := make(map[string]bool)
	var out []Asset
	for _, m := range matches {
		relPath := m[1]
		if seen[relPath] {
			continue
		}
		seen[relPath] = true
		idx := strings.LastIndex(relPath, "/")
		if idx == -1 || idx == len(relPath)-1 {
			continue
		}
		name, err := url.PathUnescape(relPath[idx+1:])
		if err != nil {
			name = relPath[idx+1:]
		}
		out = append(out, Asset{
			Name:        name,
			DownloadURL: "https://github.com" + relPath,
		})
	}
	return out, nil
}

var excludedModJarSuffixes = []string{
	"-sources.jar",
	"-source.jar",
	"-javadoc.jar",
	"-dev.jar",
	"-dev-preshadow.jar",
	"-deobf.jar",
	"-api.jar",
	"-forgepatches.jar",
	"-tests.jar",
	"-test.jar",
}

// SelectAsset picks a release asset matching globPattern.
// If globPattern is empty and preferModJar is true, it automatically selects the primary runtime mod .jar.
func SelectAsset(assets []Asset, globPattern string, preferModJar bool) (*Asset, error) {
	if len(assets) == 0 {
		return nil, fmt.Errorf("no release assets found")
	}

	var candidates []Asset
	if globPattern != "" {
		lowerPat := strings.ToLower(globPattern)
		for _, a := range assets {
			if ok, err := path.Match(lowerPat, strings.ToLower(a.Name)); err == nil && ok {
				candidates = append(candidates, a)
			}
		}
		if len(candidates) == 0 {
			names := make([]string, len(assets))
			for i, a := range assets {
				names[i] = a.Name
			}
			return nil, fmt.Errorf("no asset matched %q (available: %s)", globPattern, strings.Join(names, ", "))
		}
		if len(candidates) == 1 {
			return &candidates[0], nil
		}
	} else if preferModJar {
		for _, a := range assets {
			lower := strings.ToLower(a.Name)
			if !strings.HasSuffix(lower, ".jar") {
				continue
			}
			excluded := false
			for _, suf := range excludedModJarSuffixes {
				if strings.HasSuffix(lower, suf) {
					excluded = true
					break
				}
			}
			if !excluded {
				candidates = append(candidates, a)
			}
		}
		if len(candidates) == 0 {
			names := make([]string, len(assets))
			for i, a := range assets {
				names[i] = a.Name
			}
			return nil, fmt.Errorf("no runnable mod .jar found (available: %s)", strings.Join(names, ", "))
		}
	} else {
		return nil, fmt.Errorf("asset pattern is required when preferModJar is false")
	}

	// Deterministic tie-break: shortest filename first, then lexicographical.
	sort.Slice(candidates, func(i, j int) bool {
		if len(candidates[i].Name) != len(candidates[j].Name) {
			return len(candidates[i].Name) < len(candidates[j].Name)
		}
		return candidates[i].Name < candidates[j].Name
	})
	return &candidates[0], nil
}

// DownloadResult describes a fetched and cached GitHub release asset.
type DownloadResult struct {
	Owner     string
	Repo      string
	Tag       string
	AssetName string
	LocalPath string
	FromCache bool
}

// Fetch resolves the spec, selects the matching asset, downloads it (with caching), and returns its local path.
func (c *Client) Fetch(spec *Spec, preferModJar bool) (*DownloadResult, error) {
	if spec.DirectURL != "" {
		tag := spec.Tag
		if tag == "" {
			tag = "direct"
		}
		name := spec.DirectName
		if name == "" {
			name = path.Base(spec.DirectURL)
		}
		localPath, fromCache, err := c.downloadToCache(spec.Owner, spec.Repo, tag, name, spec.DirectURL)
		if err != nil {
			return nil, err
		}
		return &DownloadResult{
			Owner:     spec.Owner,
			Repo:      spec.Repo,
			Tag:       tag,
			AssetName: name,
			LocalPath: localPath,
			FromCache: fromCache,
		}, nil
	}

	tag := spec.Tag
	if tag == "" || strings.EqualFold(tag, "latest") {
		resolved, err := c.ResolveLatestTag(spec.Owner, spec.Repo)
		if err != nil {
			return nil, err
		}
		tag = resolved
	}

	assets, err := c.ListAssets(spec.Owner, spec.Repo, tag)
	if err != nil {
		return nil, err
	}
	chosen, err := SelectAsset(assets, spec.AssetGlob, preferModJar)
	if err != nil {
		return nil, fmt.Errorf("%s/%s@%s: %w", spec.Owner, spec.Repo, tag, err)
	}

	localPath, fromCache, err := c.downloadToCache(spec.Owner, spec.Repo, tag, chosen.Name, chosen.DownloadURL)
	if err != nil {
		return nil, err
	}
	return &DownloadResult{
		Owner:     spec.Owner,
		Repo:      spec.Repo,
		Tag:       tag,
		AssetName: chosen.Name,
		LocalPath: localPath,
		FromCache: fromCache,
	}, nil
}

func (c *Client) downloadToCache(owner, repo, tag, filename, downloadURL string) (string, bool, error) {
	destDir := filepath.Join(c.CacheDir, "github", sanitizePathElem(owner), sanitizePathElem(repo), sanitizePathElem(tag))
	destPath := filepath.Join(destDir, filepath.Base(filename))

	if !c.NoCache {
		if info, err := os.Stat(destPath); err == nil && !info.IsDir() && info.Size() > 0 {
			return destPath, true, nil
		}
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", false, fmt.Errorf("create cache dir %s: %w", destDir, err)
	}

	req, err := http.NewRequest(http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("download %s: %w", downloadURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("download %s returned HTTP %d", downloadURL, resp.StatusCode)
	}

	tmp, err := os.CreateTemp(destDir, ".dl-*.tmp")
	if err != nil {
		return "", false, err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		return "", false, fmt.Errorf("write %s: %w", destPath, err)
	}
	if err := tmp.Close(); err != nil {
		return "", false, err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", false, err
	}
	ok = true
	return destPath, false, nil
}

func sanitizePathElem(s string) string {
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	s = strings.ReplaceAll(s, "..", "_")
	return s
}
