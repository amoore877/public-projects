package ghcn

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// DefaultBaseURL is NOAA's GHCN-Daily file area.
const DefaultBaseURL = "https://www.ncei.noaa.gov/pub/data/ghcn/daily"

// Client downloads GHCN-Daily files into a cache directory and reads them
// back. The zero value is not usable; use NewClient.
type Client struct {
	BaseURL  string
	CacheDir string // e.g. $XDG_CACHE_HOME/campaign-weather
	HTTP     *http.Client
}

// DefaultCacheDir is <os.UserCacheDir>/campaign-weather.
func DefaultCacheDir() (string, error) {
	d, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "campaign-weather"), nil
}

// NewClient returns a client with a 5-minute timeout.
func NewClient(baseURL, cacheDir string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{BaseURL: baseURL, CacheDir: cacheDir, HTTP: &http.Client{Timeout: 5 * time.Minute}}
}

// StationsPath is where the station list is cached.
func (c *Client) StationsPath() string { return filepath.Join(c.CacheDir, "ghcnd-stations.txt") }

// DailyPath is where a station's daily file is cached.
func (c *Client) DailyPath(id string) string {
	return filepath.Join(c.CacheDir, "by_station", id+".csv.gz")
}

// download fetches url into path atomically (temp file, then rename).
func (c *Client) download(ctx context.Context, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "campaign-weather (GHCN-Daily reader)")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dl-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		return fmt.Errorf("GET %s: %v", url, err)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (c *Client) ensure(ctx context.Context, url, path string, refresh bool) (bool, error) {
	if !refresh {
		if _, err := os.Stat(path); err == nil {
			return false, nil
		}
	}
	return true, c.download(ctx, url, path)
}

// Stations returns the station list, downloading it (about 11 MB) the first
// time or when refresh is set.
func (c *Client) Stations(ctx context.Context, refresh bool) ([]Station, error) {
	if _, err := c.ensure(ctx, c.BaseURL+"/ghcnd-stations.txt", c.StationsPath(), refresh); err != nil {
		return nil, err
	}
	f, err := os.Open(c.StationsPath())
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseStations(f)
}

// FetchDaily makes sure a station's daily file is cached and reports whether
// it was downloaded now.
func (c *Client) FetchDaily(ctx context.Context, id string, refresh bool) (bool, error) {
	if !IsID(id) {
		return false, fmt.Errorf("%q is not a GHCN station ID", id)
	}
	return c.ensure(ctx, c.BaseURL+"/by_station/"+id+".csv.gz", c.DailyPath(id), refresh)
}

// HasDaily reports whether a station's daily file is in the cache.
func (c *Client) HasDaily(id string) bool {
	_, err := os.Stat(c.DailyPath(id))
	return err == nil
}

// LoadDaily parses a cached daily file.
func (c *Client) LoadDaily(id string) ([]Obs, error) {
	f, err := os.Open(c.DailyPath(id))
	if err != nil {
		return nil, fmt.Errorf("no cached data for %s (run: campaign-weather fetch %s)", id, id)
	}
	defer f.Close()
	return ParseDaily(f)
}
