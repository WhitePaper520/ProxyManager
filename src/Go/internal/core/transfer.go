package core

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var errPack = errors.New("备份文件格式或引用无效")

func (c Config) seal(cat Catalog, _ string) ([]byte, error) {
	data, err := json.MarshalIndent(cat, "", "  ")
	if err != nil || len(data) > 8100000 {
		return nil, errPack
	}
	return data, nil
}

func (c Config) restore(cat Catalog, source string, replace bool) (Catalog, error) {
	if len(source) > 11000000 || (!replace && cat.Imported != nil) {
		return cat, errors.New("请先处理已有草稿并检查文件大小")
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(source, "\xef\xbb\xbf"))
	var old Catalog
	if err := json.Unmarshal([]byte(trimmed), &old); err != nil || old.Feeds == nil {
		return cat, errPack
	}
	if !replace && len(cat.Feeds)+len(old.Feeds) > 40 {
		return cat, errPack
	}
	if replace && len(old.Feeds) > 40 {
		return cat, errPack
	}
	remap := map[string]string{}
	var feeds []Feed
	if !replace {
		feeds = append([]Feed{}, cat.Feeds...)
	} else {
		feeds = make([]Feed, 0, len(old.Feeds))
	}
	for _, f := range old.Feeds {
		if f.ID == "" || remap[f.ID] != "" || f.Name == "" || len(f.Nodes) == 0 || len(f.Nodes) > c.Feed.MaxNodes {
			return cat, errPack
		}
		seen := map[string]bool{}
		for i, n := range f.Nodes {
			var obj map[string]any
			if json.Unmarshal([]byte(n.Data), &obj) != nil {
				return cat, errPack
			}
			checked, e := parseNode(obj)
			if e != nil || checked.Name != n.Name || checked.Type != n.Type || seen[n.Name] {
				return cat, errPack
			}
			seen[n.Name] = true
			f.Nodes[i] = checked
		}
		if replace {
			remap[f.ID] = f.ID
		} else {
			remap[f.ID] = id()
			f.ID = remap[f.ID]
		}
		f.Hours = 0
		f.Updated = time.Now().Unix()
		if f.Kind != "url" {
			f.Kind = "file"
			f.Source = ""
		}
		feeds = append(feeds, f)
	}
	next := cat
	next.Feeds = feeds
	if replace {
		// Preserve machine-local installation & Clash home override during sync.
		next.Installed = cat.Installed
		next.ClashHome = cat.ClashHome
		next.Imported = nil
	}
	plan := old.Shared
	if plan == nil {
		plan = old.Imported
	}
	if plan != nil {
		if plan.Ports == nil || plan.Rules == nil {
			return cat, errPack
		}
		if plan.Apps == nil {
			plan.Apps = []App{}
		}
		for i, g := range plan.Groups {
			if remap[g.Feed] == "" {
				return cat, errPack
			}
			plan.Groups[i].Feed = remap[g.Feed]
		}
		if replace {
			next.Shared = plan
		} else {
			if _, e := c.Compile(next, plan); e != nil {
				return cat, errPack
			}
			next.Imported = plan
		}
	} else if replace {
		next.Shared = nil
	}
	return next, nil
}