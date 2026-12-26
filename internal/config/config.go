package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Config holds runtime settings for the Kino server.
type Config struct {
	Addr        string
	DataDir     string
	Prefix      string
	Origins     []string
	IngestToken string
	CurioURL    string
	YuyanURL    string
	BrowseRoots []string
	Version     string
}

func NormalizePrefix(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" || p == "/" {
		return "/", nil
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	if strings.Contains(p, "..") {
		return "", fmt.Errorf("invalid prefix: %s", raw)
	}
	return p, nil
}

// Five-directory storage contract (strictly zero inbox directory).
func (c Config) CatalogDir() string    { return filepath.Join(c.DataDir, "catalog") }
func (c Config) MediaDir() string      { return filepath.Join(c.DataDir, "media") }
func (c Config) TrashDir() string      { return filepath.Join(c.DataDir, "trash") }
func (c Config) CacheDir() string      { return filepath.Join(c.DataDir, "cache") }
func (c Config) UploadsDir() string    { return filepath.Join(c.DataDir, "uploads") }
func (c Config) DBPath() string        { return filepath.Join(c.CatalogDir(), "kino.sqlite") }
func (c Config) ArtworkDir() string    { return filepath.Join(c.CatalogDir(), "artwork") }
func (c Config) SubtitlesDir() string  { return filepath.Join(c.CatalogDir(), "subtitles") }
func (c Config) FontsDir() string      { return filepath.Join(c.CatalogDir(), "fonts") }
func (c Config) HighlightsDir() string { return filepath.Join(c.CatalogDir(), "highlights") }
func (c Config) HLSDir() string        { return filepath.Join(c.CacheDir(), "hls") }
func (c Config) ExportsDir() string    { return filepath.Join(c.CacheDir(), "exports") }
func (c Config) SpritesDir() string    { return filepath.Join(c.CacheDir(), "sprites") }
func (c Config) CUDADir() string       { return filepath.Join(c.CacheDir(), "cuda") }
func (c Config) TmpDir() string        { return filepath.Join(c.CacheDir(), "tmp") }

func (c Config) EnsureDirs() error {
	dirs := []string{
		c.CatalogDir(),
		c.ArtworkDir(),
		c.SubtitlesDir(),
		filepath.Join(c.FontsDir(), "global"),
		filepath.Join(c.FontsDir(), "works"),
		c.HighlightsDir(),
		filepath.Join(c.MediaDir(), "movies"),
		filepath.Join(c.MediaDir(), "series"),
		c.TrashDir(),
		c.CacheDir(),
		c.HLSDir(),
		c.ExportsDir(),
		c.SpritesDir(),
		c.CUDADir(),
		c.TmpDir(),
		c.UploadsDir(),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("create dir %s: %w", d, err)
		}
	}
	return nil
}

func ParseCSVEnv(name string, fallback []string) []string {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	var out []string
	for _, item := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(item); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
