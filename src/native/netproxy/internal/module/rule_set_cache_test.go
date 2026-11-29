package module

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Fanju6/NetProxy-Magisk/src/native/netproxy/internal/paths"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/hash"
	"github.com/sagernet/sing-box/experimental/cachefile"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
)

func withRuleSetCache(t *testing.T, path string, use func(*cachefile.CacheFile)) {
	t.Helper()
	cache := cachefile.New(context.Background(), log.NewNOPFactory().Logger(), option.CacheFileOptions{Enabled: true, Path: path})
	scope := adapter.NewScope(context.Background(), log.NewNOPFactory().Logger())
	if err := cache.Start(adapter.StartStateInitialize, scope); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := scope.Close(); err != nil {
			t.Error(err)
		}
	}()
	use(cache)
}

func urlHash(url string) []byte {
	sum := sha256.Sum256([]byte(url))
	return sum[:]
}

// 模块更新替换内置规则文件、迁移规则地址后，sing-box 会因缓存记录不符而在启动阶段同步下载规则；
// 经由尚未就绪的 WireGuard 端点下载会让核心退出。校准后核心直接加载本地文件。
func TestAlignRuleSetCacheLetsCoreLoadBundledRulesWithoutDownloading(t *testing.T) {
	singBoxDir := t.TempDir()
	if err := os.WriteFile(paths.SingBoxConfig(singBoxDir), []byte(`{
  "experimental": {"cache_file": {"enabled": true, "path": "cache.db"}},
  "route": {"rule_set": [
    {"type": "remote", "tag": ["geoip/cn", "geosite/cn"], "format": "binary",
     "url": "https://example.test/sing/geo/{tag}.srs", "path": "./rules/remote/{tag}.srs"},
    {"type": "remote", "tag": "custom", "format": "binary", "url": "https://example.test/custom.srs"}
  ]}
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"geoip/cn.srs": "new geoip", "geosite/cn.srs": "geosite"} {
		path := filepath.Join(singBoxDir, "rules", "remote", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	updated := time.Unix(1_700_000_000, 0)
	cachePath := filepath.Join(singBoxDir, "cache.db")
	withRuleSetCache(t, cachePath, func(cache *cachefile.CacheFile) {
		for tag, saved := range map[string]*adapter.SavedBinary{
			// 旧安装包的内置文件与固定提交地址：文件 hash 与地址都已不符。
			"geoip/cn":   {Hash: hash.MakeHash([]byte("old geoip")), URLHash: urlHash("https://example.test/pinned/geo/geoip/cn.srs"), LastUpdated: updated, LastEtag: "old"},
			"geosite/cn": {Hash: hash.MakeHash([]byte("geosite")), URLHash: urlHash("https://example.test/sing/geo/geosite/cn.srs"), LastUpdated: updated, LastEtag: "current"},
			// 没有本地 path 的规则集只有缓存这一份内容，不能被改写。
			"custom": {Content: []byte("custom"), Hash: hash.MakeHash([]byte("custom")), URLHash: urlHash("https://example.test/old-custom.srs"), LastUpdated: updated, LastEtag: "custom"},
		} {
			if err := cache.SaveRuleSet(tag, saved); err != nil {
				t.Fatal(err)
			}
		}
	})

	if err := alignRuleSetCache(context.Background(), singBoxDir); err != nil {
		t.Fatalf("校准规则集缓存失败: %v", err)
	}

	withRuleSetCache(t, cachePath, func(cache *cachefile.CacheFile) {
		stale := cache.LoadRuleSet("geoip/cn")
		if stale == nil || !stale.Hash.Equal(hash.MakeHash([]byte("new geoip"))) ||
			string(stale.URLHash) != string(urlHash("https://example.test/sing/geo/geoip/cn.srs")) ||
			!stale.LastUpdated.IsZero() || stale.LastEtag != "" {
			t.Fatalf("不符的记录未校准为当前文件与地址: %+v", stale)
		}
		current := cache.LoadRuleSet("geosite/cn")
		if current == nil || !current.LastUpdated.Equal(updated) || current.LastEtag != "current" {
			t.Fatalf("一致的记录被改写: %+v", current)
		}
		custom := cache.LoadRuleSet("custom")
		if custom == nil || string(custom.Content) != "custom" || custom.LastEtag != "custom" {
			t.Fatalf("没有本地文件的规则集缓存被改写: %+v", custom)
		}
	})
}
