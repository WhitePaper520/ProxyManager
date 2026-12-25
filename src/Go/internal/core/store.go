package core

import (
	"database/sql"
	"encoding/json"
	"errors"
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
)

type Request struct {
	Op, ID, Name, Kind, Source, Node, Note string
	Revision                               int64
	Enabled, Force, Replace                bool
	Plan                                   *Plan
}
type Manager struct {
	mu      sync.Mutex
	profile Profile
	cfg     Config
	db      *sql.DB
	cat     Catalog
	issue   string
	pending *Feed
	draft     *Plan
	token     string
	expiry    time.Time
	dynPorts  []int
	dynGroups []string
}
type Result = map[string]any

var invalidDB = errors.New("目录非空或资料库无效，已停止初始化，请核对数据目录")
var stale = errors.New("配置已变化或预览已过期，请刷新后重试")

func Open(p Profile, c Config) *Manager {
	s := &Manager{profile: p, cfg: c}
	if p.Demo {
		return s
	}
	if err := s.connect(false); err != nil {
		s.issue = invalidDB.Error()
	}
	return s
}
func (s *Manager) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		s.db.Close()
		s.db = nil
	}
}
func (s *Manager) connect(create bool) error {
	path := s.profile.Root
	for _, d := range []string{filepath.Dir(path), path} {
		info, e := os.Lstat(d)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return invalidDB
		}
		actual, e := filepath.EvalSymlinks(d)
		if e != nil || !strings.EqualFold(filepath.Clean(actual), filepath.Clean(d)) {
			return invalidDB
		}
	}
	files, e := os.ReadDir(path)
	if e != nil && !os.IsNotExist(e) {
		return invalidDB
	}
	file := filepath.Join(path, "proxy.db")
	if len(files) == 0 {
		if !create {
			return nil
		}
		if os.MkdirAll(path, 0700) != nil {
			return invalidDB
		}
		f, e := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return invalidDB
		}
		f.Close()
	} else {
		if create {
			return invalidDB
		}
		info, e := os.Lstat(file)
		if e != nil || !info.Mode().IsRegular() || info.Size() < 100 {
			return invalidDB
		}
		for _, entry := range files {
			if strings.HasPrefix(entry.Name(), "proxy.db") && entry.Type()&os.ModeSymlink != 0 {
				return invalidDB
			}
		}
	}
	db, e := sql.Open("sqlite3", file)
	if e != nil {
		return invalidDB
	}
	db.SetMaxOpenConns(1)
	defer func() {
		if s.db == nil {
			db.Close()
		}
	}()
	if create {
		tx, e := db.Begin()
		if e != nil {
			return invalidDB
		}
		defer tx.Rollback()
		if _, e = tx.Exec("CREATE TABLE desktop_v2 (id INTEGER PRIMARY KEY CHECK(id=1),revision INTEGER NOT NULL,body BLOB NOT NULL)"); e != nil {
			return invalidDB
		}
		raw, _ := json.Marshal(Catalog{Feeds: []Feed{}, Instances: []json.RawMessage{}})
		if _, e = tx.Exec("INSERT INTO desktop_v2 VALUES(1,0,?)", raw); e != nil || tx.Commit() != nil {
			return invalidDB
		}
	}
	var raw []byte
	var rev int64
	var cat Catalog
	if db.QueryRow("SELECT revision,body FROM desktop_v2 WHERE id=1").Scan(&rev, &raw) != nil || json.Unmarshal(raw, &cat) != nil || cat.Feeds == nil || cat.Revision != rev {
		return invalidDB
	}
	s.db = db
	s.cat = cat
	return nil
}
func (s *Manager) State() Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.profile.State()
	if s.profile.Demo {
		return state
	}
	state["ready"] = s.db != nil
	state["readOnly"] = s.cfg.Security.ReadOnly
	state["fresh"] = s.db == nil && s.issue == "" && !s.cfg.Security.ReadOnly
	state["error"] = s.issue
	eff := s.effectiveLocked()
	state["presets"] = eff.Apps.Presets
	state["ignored"] = eff.Ignored
	state["clashHome"] = s.cat.ClashHome
	state["effectiveClashHome"] = eff.ResolvedClashHome()
	state["external"] = eff.Desktop.External
	r := eff.Reserved
	state["reserved"] = Result{"ports": append(slices.Clone(r.Ports), eff.Desktop.External...), "portsFrom": r.PortsFrom, "targets": append(slices.Clone(r.Groups), r.Direct...)}
	return state
}
func (s *Manager) effectiveLocked() Config {
	return s.cfg.WithClashEnv(s.cat.ClashHome, s.dynPorts, s.dynGroups)
}
func (s *Manager) EffectiveConfig() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effectiveLocked()
}
func (s *Manager) SetDynamicEnv(ports []int, groups []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dynPorts = slices.Clone(ports)
	s.dynGroups = slices.Clone(groups)
}
func viewNodes(nodes []Node) []Node {
	out := slices.Clone(nodes)
	for i := range out {
		out[i].Data = ""
	}
	return out
}
func (s *Manager) List() json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile.Demo {
		return s.profile.List()
	}
	feeds := slices.Clone(s.cat.Feeds)
	for i, f := range feeds {
		feeds[i].Source = ""
		feeds[i].Nodes = viewNodes(f.Nodes)
	}
	b, _ := json.Marshal(Result{"feeds": feeds, "revision": s.cat.Revision, "shared": s.cat.Shared, "imported": s.cat.Imported, "installed": s.cat.Installed != nil, "templates": []string{}, "snapshots": []int{}, "demo": false})
	return b
}
func (s *Manager) save(next Catalog) (Result, error) {
	next.Revision = s.cat.Revision + 1
	b, e := json.Marshal(next)
	if e != nil || len(b) > 8100000-48 {
		return nil, errors.New("资料库超过可迁移大小限制")
	}
	r, e := s.db.Exec("UPDATE desktop_v2 SET body=?,revision=? WHERE id=1 AND revision=?", b, next.Revision, s.cat.Revision)
	if e != nil {
		return nil, errors.New("资料库保存失败")
	}
	if n, e := r.RowsAffected(); e != nil || n != 1 {
		return nil, stale
	}
	s.cat = next
	s.token = ""
	s.pending = nil
	s.draft = nil
	return Result{"ok": true}, nil
}
func (s *Manager) Command(q Request) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile.Demo || s.issue != "" {
		return nil, errors.New("演示或异常环境不允许操作")
	}
	if s.cfg.Security.ReadOnly && q.Op != "shared-preview" {
		return nil, errors.New("资料库为只读")
	}
	if q.Op == "initialize" && s.db == nil {
		if e := s.connect(true); e != nil {
			s.issue = invalidDB.Error()
			return nil, e
		}
		return Result{"ok": true}, nil
	}
	if s.db == nil || q.Revision != s.cat.Revision {
		return nil, stale
	}
	next := s.cat
	next.Feeds = append([]Feed{}, s.cat.Feeds...)
	idx := slices.IndexFunc(next.Feeds, func(f Feed) bool { return f.ID == q.ID })
	switch q.Op {
	case "preview", "update":
		s.token = ""
		if q.ID != "" && idx < 0 {
			return nil, stale
		}
		f := Feed{ID: q.ID, Name: strings.TrimSpace(q.Name), Kind: q.Kind, Enabled: q.Enabled, Updated: time.Now().Unix(), Note: q.Note}
		if q.Op == "update" {
			if idx < 0 || next.Feeds[idx].Kind != "url" {
				return nil, errFeed
			}
			f = next.Feeds[idx]
			f.Updated = time.Now().Unix()
			q.Source = f.Source
		}
		if f.Name == "" || len(f.Name) > 240 || len(f.Note) > 1000 {
			return nil, errFeed
		}
		if f.ID == "" {
			if len(next.Feeds) >= 40 {
				return nil, errFeed
			}
			f.ID = id()
		}
		var e error
		if q.Source == "" && idx >= 0 && f.Kind == next.Feeds[idx].Kind {
			f.Nodes = next.Feeds[idx].Nodes
			f.Source = next.Feeds[idx].Source
		} else {
			content := q.Source
			if f.Kind == "url" {
				f.Source = strings.TrimSpace(q.Source)
				content, e = fetch(f.Source, s.cfg.Feed.MaxBytes)
				if e != nil {
					return nil, e
				}
			} else if f.Kind != "file" {
				return nil, errFeed
			}
			f.Nodes, e = s.cfg.Parse(content)
			if e != nil {
				return nil, e
			}
		}
		if q.Op == "preview" {
			s.pending = &f
			s.draft = nil
			s.token = id()
			s.expiry = time.Now().Add(5 * time.Minute)
			return Result{"hash": s.token, "nodes": viewNodes(f.Nodes)}, nil
		}
		next.Feeds[idx] = f
	case "saveFeed":
		var f Feed
		if q.Node != "" {
			if s.pending == nil || s.token == "" || s.token != q.Node || time.Now().After(s.expiry) || ((q.ID == "" && slices.ContainsFunc(next.Feeds, func(x Feed) bool { return x.ID == s.pending.ID })) || (q.ID != "" && (idx < 0 || s.pending.ID != q.ID))) {
				return nil, stale
			}
			f = *s.pending
		} else {
			if q.ID != "" && idx < 0 {
				return nil, stale
			}
			f = Feed{ID: q.ID, Name: strings.TrimSpace(q.Name), Kind: q.Kind, Enabled: q.Enabled, Updated: time.Now().Unix(), Note: q.Note}
			if f.Name == "" || len(f.Name) > 240 || len(f.Note) > 1000 {
				return nil, errFeed
			}
			if f.ID == "" {
				if len(next.Feeds) >= 40 {
					return nil, errFeed
				}
				f.ID = id()
			}
			var e error
			if q.Source == "" && idx >= 0 && f.Kind == next.Feeds[idx].Kind {
				f.Nodes = next.Feeds[idx].Nodes
				f.Source = next.Feeds[idx].Source
			} else {
				content := q.Source
				if f.Kind == "url" {
					f.Source = strings.TrimSpace(q.Source)
					content, e = fetch(f.Source, s.cfg.Feed.MaxBytes)
					if e != nil {
						return nil, e
					}
				} else if f.Kind != "file" {
					return nil, errFeed
				}
				f.Nodes, e = s.cfg.Parse(content)
				if e != nil {
					return nil, e
				}
			}
		}
		if idx < 0 {
			next.Feeds = append(next.Feeds, f)
		} else {
			next.Feeds[idx] = f
		}
	case "removeFeed":
		if idx < 0 {
			return nil, stale
		}
		next.Feeds = slices.Delete(next.Feeds, idx, idx+1)
	case "shared-preview":
		s.token = ""
		v, e := s.effectiveLocked().Compile(next, q.Plan)
		if e != nil {
			return nil, e
		}
		s.token = id()
		v.Token = s.token
		s.expiry = time.Now().Add(5 * time.Minute)
		s.pending = nil
		s.draft = q.Plan
		return v, nil
	case "shared-save":
		if q.Plan == nil {
			return nil, stale
		}
		next.Shared = q.Plan
		next.Imported = nil
	case "restore":
		migrated, e := s.effectiveLocked().restore(next, q.Source, q.Replace)
		if e != nil {
			return nil, e
		}
		return s.save(migrated)
	case "set-clash-home":
		next.ClashHome = strings.TrimSpace(q.Source)
		return s.save(next)
	case "discard":
		next.Imported = nil
	default:
		return nil, errors.New("未支持的桌面操作")
	}
	for _, plan := range []*Plan{next.Shared, next.Imported} {
		if plan != nil {
			if _, e := s.effectiveLocked().Compile(next, plan); e != nil {
				return nil, e
			}
		}
	}
	return s.save(next)
}
func (s *Manager) valid(q Request) bool {
	return s.token != "" && s.token == q.Source && s.draft != nil && reflect.DeepEqual(q.Plan, s.draft) && time.Now().Before(s.expiry)
}
func (s *Manager) Export(q Request) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile.Demo || s.db == nil || s.cat.Revision != q.Revision {
		return nil, stale
	}
	if q.Op == "export" {
		if s.cat.Imported != nil && s.cat.Shared != nil {
			return nil, errors.New("请先处理迁移草稿，避免备份恢复时丢失草稿")
		}
		copyCat := s.cat
		copyCat.Installed = nil
		copyCat.ClashHome = ""
		return s.cfg.seal(copyCat, "")
	}
	if q.Op != "shared-mobile" || q.Plan == nil {
		return nil, stale
	}
	eff := s.effectiveLocked()
	v, e := eff.Compile(s.cat, q.Plan)
	if e != nil {
		return nil, e
	}
	return v.Mobile(eff)
}
func (s *Manager) Snapshot() (Catalog, Config, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cat, s.effectiveLocked(), s.db != nil && !s.profile.Demo && s.issue == ""
}
func (s *Manager) ValidateDraft(q Request) (*Preview, Catalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile.Demo || s.issue != "" || s.db == nil || q.Revision != s.cat.Revision || q.Plan == nil {
		return nil, s.cat, stale
	}
	v, err := s.effectiveLocked().Compile(s.cat, q.Plan)
	if err != nil {
		return nil, s.cat, err
	}
	return v, s.cat, nil
}
func (s *Manager) CommitInstall(rev int64, plan *Plan, inst *Installation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile.Demo || s.issue != "" || s.db == nil || rev != s.cat.Revision {
		return stale
	}
	next := s.cat
	next.Installed = inst
	if plan != nil {
		next.Shared = plan
		next.Imported = nil
	}
	_, err := s.save(next)
	return err
}
func (s *Manager) CommitSelect(rev int64, groupName, nodeName string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile.Demo || s.issue != "" || s.db == nil || rev != s.cat.Revision || s.cat.Shared == nil {
		return stale
	}
	next := s.cat
	planCopy := *s.cat.Shared
	planCopy.Groups = slices.Clone(s.cat.Shared.Groups)
	found := false
	for i := range planCopy.Groups {
		if planCopy.Groups[i].Name == groupName {
			planCopy.Groups[i].Node = nodeName
			found = true
		}
	}
	if !found {
		return errors.New("策略组不存在")
	}
	next.Shared = &planCopy
	_, err := s.save(next)
	return err
}
