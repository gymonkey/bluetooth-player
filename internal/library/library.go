// Package library 索引限定目录下的音频文件，读取标签与时长。
package library

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Track 是曲库中的一首歌。
type Track struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Artist      string  `json:"artist"`
	Album       string  `json:"album"`
	DurationSec float64 `json:"durationSec"`
	RelPath     string  `json:"path"`
	TrackNo     int     `json:"trackNo,omitempty"`
	Favorite    bool    `json:"favorite"`
}

// Library 管理曲库索引、收藏与封面缓存。
type Library struct {
	root string
	exts map[string]bool

	mu      sync.RWMutex
	tracks  []*Track
	byID    map[string]*Track
	covers  map[string][]byte
	scanGen int
	busy    bool

	onChange func()
}

// New 创建曲库。onChange 在每次扫描完成后回调。
func New(root string, extensions []string, onChange func()) *Library {
	exts := map[string]bool{}
	for _, e := range extensions {
		exts[strings.TrimPrefix(strings.ToLower(e), ".")] = true
	}
	if len(exts) == 0 {
		exts["mp3"] = true
	}
	return &Library{
		root:     root,
		exts:     exts,
		byID:     map[string]*Track{},
		covers:   map[string][]byte{},
		onChange: onChange,
	}
}

// Root 返回音乐根目录。
func (l *Library) Root() string { return l.root }

// Busy 返回是否正在扫描。
func (l *Library) Busy() bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.busy
}

// SetOnChange 替换扫描完成回调。
func (l *Library) SetOnChange(cb func()) {
	l.mu.Lock()
	l.onChange = cb
	l.mu.Unlock()
}

// SetFavorites 批量恢复收藏标记。
func (l *Library) SetFavorites(ids []string) {
	if len(ids) == 0 {
		return
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	l.mu.Lock()
	for _, t := range l.tracks {
		t.Favorite = set[t.ID]
	}
	l.mu.Unlock()
}

// TriggerRescan 在后台执行一次完整扫描。已在扫描时直接返回。
func (l *Library) TriggerRescan() {
	l.mu.Lock()
	if l.busy {
		l.mu.Unlock()
		return
	}
	l.busy = true
	l.scanGen++
	l.mu.Unlock()
	go l.scan()
}

// naturalLess 比较两个字符串：连续数字按数值大小比较，其余按字符比较。
// 使 "P2" 排在 "P10" 之前。
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		da, db := isDigit(a[0]), isDigit(b[0])
		if da && db {
			// 跳过前导零后比较数字长度，再逐位比较
			an, bn := numericPrefix(a), numericPrefix(b)
			av := strings.TrimLeft(an, "0")
			bv := strings.TrimLeft(bn, "0")
			if len(av) != len(bv) {
				return len(av) < len(bv)
			}
			if av != bv {
				return av < bv
			}
			a, b = a[len(an):], b[len(bn):]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func numericPrefix(s string) string {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return s[:i]
}

func (l *Library) scan() {
	var files []string
	_ = filepath.WalkDir(l.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 跳过无权限或已消失的条目
		}
		if d.IsDir() {
			return nil
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
		if !l.exts[ext] {
			return nil
		}
		files = append(files, path)
		return nil
	})

	favorite := map[string]bool{}
	l.mu.RLock()
	for _, t := range l.tracks {
		if t.Favorite {
			favorite[t.ID] = true
		}
	}
	l.mu.RUnlock()

	trackCh := make(chan string)
	var wg sync.WaitGroup
	results := make([]*Track, 0, len(files))
	var resMu sync.Mutex
	for range 6 {
		wg.Go(func() {
			for p := range trackCh {
				if t := l.readTrack(p); t != nil {
					resMu.Lock()
					results = append(results, t)
					resMu.Unlock()
				}
			}
		})
	}
	for _, f := range files {
		trackCh <- f
	}
	close(trackCh)
	wg.Wait()

	for _, t := range results {
		if favorite[t.ID] {
			t.Favorite = true
		}
	}
	sort.Slice(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if a.RelPath != b.RelPath {
			// 自然排序：P2 排在 P10 前，而不是按字符串序 P1、P10、P100
			return naturalLess(a.RelPath, b.RelPath)
		}
		return a.TrackNo < b.TrackNo
	})

	l.mu.Lock()
	l.tracks = results
	l.byID = make(map[string]*Track, len(results))
	for _, t := range results {
		l.byID[t.ID] = t
	}
	l.busy = false
	cb := l.onChange
	l.mu.Unlock()
	if cb != nil {
		go cb()
	}
}

// readTrack 解析单个文件；越界符号链接返回 nil。
func (l *Library) readTrack(path string) *Track {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil
	}
	rootAbs, _ := filepath.EvalSymlinks(l.root)
	rootAbs = filepath.Clean(rootAbs)
	if resolved != rootAbs && !strings.HasPrefix(resolved, rootAbs+string(filepath.Separator)) {
		return nil // 拒绝越界符号链接
	}
	rel, err := filepath.Rel(l.root, abs)
	if err != nil {
		return nil
	}

	t := &Track{RelPath: filepath.ToSlash(rel)}
	sum := sha1.Sum([]byte(t.RelPath))
	t.ID = "t_" + hex.EncodeToString(sum[:])[:12]

	t.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if tags, err := readTags(abs); err == nil {
		if s := strings.TrimSpace(tags.Title()); s != "" {
			t.Title = s
		}
		t.Artist = strings.TrimSpace(tags.Artist())
		t.Album = strings.TrimSpace(tags.Album())
		t.TrackNo, _ = tags.Track()
	}
	if strings.EqualFold(filepath.Ext(path), ".mp3") {
		t.DurationSec = mp3Duration(abs)
	}
	if t.Artist == "" {
		t.Artist = "未知艺术家"
	}
	if t.Album == "" {
		t.Album = "未知专辑"
	}
	return t
}

// PathOf 返回曲目在宿主机上的绝对路径（仅内部发给 mpv 使用）。
func (l *Library) PathOf(id string) (string, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	t, ok := l.byID[id]
	if !ok {
		return "", false
	}
	return filepath.Join(l.root, filepath.FromSlash(t.RelPath)), true
}

// TrackOf 返回曲目元数据副本。
func (l *Library) TrackOf(id string) (Track, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	t, ok := l.byID[id]
	if !ok {
		return Track{}, false
	}
	return *t, true
}

// All 返回曲库全量副本。
func (l *Library) All() []Track {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]Track, len(l.tracks))
	for i, t := range l.tracks {
		out[i] = *t
	}
	return out
}

// Count 返回曲目总数。
func (l *Library) Count() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return len(l.tracks)
}

// Query 按关键字搜索并排序，返回一页结果。
func (l *Library) Query(q, sortKey string, favoritesOnly bool, page, pageSize int) ([]Track, int) {
	all := l.All()
	key := strings.ToLower(strings.TrimSpace(q))
	var rows []Track
	for _, t := range all {
		if favoritesOnly && !t.Favorite {
			continue
		}
		if key != "" && !strings.Contains(strings.ToLower(t.Title+" "+t.Artist+" "+t.Album), key) {
			continue
		}
		rows = append(rows, t)
	}
	switch sortKey {
	case "title":
		sort.SliceStable(rows, func(i, j int) bool { return strings.ToLower(rows[i].Title) < strings.ToLower(rows[j].Title) })
	case "artist":
		sort.SliceStable(rows, func(i, j int) bool { return strings.ToLower(rows[i].Artist) < strings.ToLower(rows[j].Artist) })
	case "duration":
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].DurationSec < rows[j].DurationSec })
	}
	total := len(rows)
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 500 {
		pageSize = 200
	}
	start := (page - 1) * pageSize
	if start >= total {
		return nil, total
	}
	end := min(start+pageSize, total)
	return rows[start:end], total
}

// SetFavorite 设置收藏并持久化到内存索引。
func (l *Library) SetFavorite(id string, fav bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.byID[id]
	if !ok {
		return false
	}
	t.Favorite = fav
	return true
}

// Favorites 返回全部收藏 ID。
func (l *Library) Favorites() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []string
	for _, t := range l.tracks {
		if t.Favorite {
			out = append(out, t.ID)
		}
	}
	return out
}

// Cover 返回内嵌封面图；无封面时为 nil。
func (l *Library) Cover(id string, maxBytes int) ([]byte, string) {
	l.mu.Lock()
	if data, ok := l.covers[id]; ok {
		l.mu.Unlock()
		if len(data) == 0 {
			return nil, ""
		}
		return data, detectMIME(data)
	}
	l.mu.Unlock()

	l.mu.RLock()
	t, ok := l.byID[id]
	l.mu.RUnlock()
	if !ok {
		return nil, ""
	}
	pic, err := readPicture(filepath.Join(l.root, filepath.FromSlash(t.RelPath)))
	if err != nil || pic == nil || len(pic.Data) == 0 || len(pic.Data) > maxBytes {
		l.mu.Lock()
		l.covers[id] = nil // 记录空结果，避免重复读文件
		l.mu.Unlock()
		return nil, ""
	}
	l.mu.Lock()
	l.covers[id] = pic.Data
	l.mu.Unlock()
	return pic.Data, detectMIME(pic.Data)
}

func detectMIME(data []byte) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8:
		return "image/jpeg"
	case len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	default:
		return "application/octet-stream"
	}
}

// String 便于日志。
func (l *Library) String() string {
	return fmt.Sprintf("曲库 %s（%d 首）", l.root, l.Count())
}
