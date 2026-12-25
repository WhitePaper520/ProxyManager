package core

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// ReadSelection accepts only paths returned by the native picker.
func ReadSelection(path string, pack bool, yamlLimit int) (map[string]string, error) {
	ext := strings.ToLower(filepath.Ext(path))
	limit := yamlLimit
	if pack {
		limit = 11000000
	}
	if (pack && ext != ".json") || (!pack && ext != ".yaml" && ext != ".yml") {
		return nil, errors.New("文件类型不匹配")
	}
	invalid := errors.New("请选择大小符合限制的本地 UTF-8 文件")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > int64(limit) {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return nil, invalid
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	defer clear(raw)
	if err != nil || len(raw) > limit || !utf8.Valid(raw) {
		return nil, invalid
	}
	body := strings.TrimPrefix(string(raw), "\uFEFF")
	if strings.TrimSpace(body) == "" {
		return nil, invalid
	}
	return map[string]string{"name": filepath.Base(path), "text": body}, nil
}
