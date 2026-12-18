package library

import (
	"path/filepath"
	"testing"
)

// testdata/music 内含 4 首带标签的合成 MP3（见 README），作为扫描测试夹具。
func TestScanAndQuery(t *testing.T) {
	root, err := filepath.Abs("../../testdata/music")
	if err != nil {
		t.Fatal(err)
	}
	l := New(root, []string{"mp3"}, nil)
	l.scan()
	if got := l.Count(); got != 4 {
		t.Fatalf("曲库应为 4 首，实际 %d", got)
	}

	// 标签与时长
	tr, ok := l.TrackOf(mustID(t, l, "Golden Hour"))
	if !ok {
		t.Fatal("找不到 Golden Hour")
	}
	if tr.Artist != "Milo West" || tr.Album != "Afterglow" {
		t.Fatalf("标签解析错误: %+v", tr)
	}
	if tr.DurationSec < 11 || tr.DurationSec > 13 {
		t.Fatalf("时长解析异常: %v（期望约 12 秒）", tr.DurationSec)
	}
	// 无 Xing 头的 CBR 文件按码率估算，允许 ±1 秒
	tr2, _ := l.TrackOf(mustID(t, l, "森林漫步"))
	if tr2.DurationSec < 14 || tr2.DurationSec > 16 {
		t.Fatalf("森林漫步时长异常: %v（期望约 15 秒）", tr2.DurationSec)
	}

	// 搜索
	rows, total := l.Query("远山", "", false, 1, 100)
	if total != 1 || len(rows) != 1 || rows[0].Title != "远山来信" {
		t.Fatalf("搜索结果异常: total=%d rows=%v", total, rows)
	}

	// 收藏
	id := mustID(t, l, "远山来信")
	if !l.SetFavorite(id, true) {
		t.Fatal("设置收藏失败")
	}
	if len(l.Favorites()) != 1 {
		t.Fatalf("收藏数应为 1，实际 %d", len(l.Favorites()))
	}
	if rows2, _ := l.Query("", "", true, 1, 100); len(rows2) != 1 {
		t.Fatalf("收藏过滤异常: %v", rows2)
	}

	// 重扫后收藏保留
	l.scan()
	tr, ok = l.TrackOf(id)
	if !ok || !tr.Favorite {
		t.Fatal("重扫后收藏丢失")
	}
}

func mustID(t *testing.T, l *Library, title string) string {
	t.Helper()
	for _, tr := range l.All() {
		if tr.Title == title {
			return tr.ID
		}
	}
	t.Fatalf("曲库中不存在 %s", title)
	return ""
}

func TestPathOfRejectsUnknown(t *testing.T) {
	l := New("/nonexistent", []string{"mp3"}, nil)
	if _, ok := l.PathOf("t_missing"); ok {
		t.Fatal("未知 ID 不应返回路径")
	}
}

func TestNaturalSort(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"P1 E01-狐假虎威.mp3", "P2 E02-塞翁失马.mp3", true},
		{"P2 E02-塞翁失马.mp3", "P10 E10-鹊巢鸠占.mp3", true},
		{"P10 E10-鹊巢鸠占.mp3", "P100 E100-乘龙佳婿.mp3", true},
		{"P100 E100-乘龙佳婿.mp3", "P10 E10-鹊巢鸠占.mp3", false},
		{"P9 E09-自相矛盾.mp3", "P10 E10-鹊巢鸠占.mp3", true},
		{"01 - Golden Hour.mp3", "02 - 远山来信.mp3", true},
		{"a01", "a1", false}, // 数值相同：视为相等，不判定小于
	}
	for _, c := range cases {
		if got := naturalLess(c.a, c.b); got != c.want {
			t.Errorf("naturalLess(%q, %q) = %v，期望 %v", c.a, c.b, got, c.want)
		}
	}
}
