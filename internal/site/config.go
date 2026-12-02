package site

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config is site.yaml at the repository root. Every field is optional.
type Config struct {
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Lang        string `yaml:"lang"`
	// BaseURL is the public origin, e.g. https://notes.example.com. It makes
	// RSS and sitemap links absolute.
	BaseURL string `yaml:"base_url"`
	// BasePath is the path prefix when the site is not served from the root,
	// e.g. /notes. Every generated link includes it.
	BasePath string `yaml:"base_path"`
}

func loadConfig(path string) (Config, error) {
	cfg := Config{Title: "知识库", Lang: "zh-CN"}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return cfg, fmt.Errorf("%s：%w", path, err)
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	cfg.BasePath = strings.TrimRight(cfg.BasePath, "/")
	if cfg.BasePath != "" && !strings.HasPrefix(cfg.BasePath, "/") {
		cfg.BasePath = "/" + cfg.BasePath
	}
	return cfg, nil
}
