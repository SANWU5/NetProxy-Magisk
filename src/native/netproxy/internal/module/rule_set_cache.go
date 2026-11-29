package module

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Fanju6/NetProxy-Magisk/src/native/netproxy/internal/paths"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/hash"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/experimental/cachefile"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	SJSON "github.com/sagernet/sing/common/json"
)

// alignRuleSetCache 在核心冷启动前校准带本地 path 的远程规则集缓存记录。
// sing-box 发现缓存记录的下载地址或文件 hash 与当前不符时，会放弃本地文件并在启动阶段同步下载；
// 下载走默认出站，而 WireGuard 等端点要到 PostStart 才就绪，此时下载失败会让整个核心退出。
// 模块更新替换内置规则文件、迁移规则地址都会造成这种不符。校准为当前文件与地址并清零更新时间后，
// 核心启动时直接加载本地文件，就绪后在后台立即重新下载。一致的记录与没有本地文件的规则集保持不变。
func alignRuleSetCache(ctx context.Context, singBoxDir string) error {
	content, err := os.ReadFile(paths.SingBoxConfig(singBoxDir))
	if err != nil {
		return err
	}
	var config struct {
		Experimental struct {
			CacheFile option.CacheFileOptions `json:"cache_file"`
		} `json:"experimental"`
		Route struct {
			RuleSet []option.RuleSet `json:"rule_set"`
		} `json:"route"`
	}
	if err := SJSON.Unmarshal(content, &config); err != nil {
		return fmt.Errorf("解析主配置规则集失败: %w", err)
	}
	if !config.Experimental.CacheFile.Enabled {
		return nil
	}
	cacheOptions := config.Experimental.CacheFile
	if cacheOptions.Path == "" {
		cacheOptions.Path = "cache.db"
	}
	cacheOptions.Path = resolveCorePath(singBoxDir, cacheOptions.Path)
	if _, err := os.Stat(cacheOptions.Path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}

	logger := log.NewNOPFactory().Logger()
	cache := cachefile.New(ctx, logger, cacheOptions)
	scope := adapter.NewScope(ctx, logger)
	if err := cache.Start(adapter.StartStateInitialize, scope); err != nil {
		return fmt.Errorf("打开核心缓存失败: %w", err)
	}
	alignErr := alignRemoteRuleSets(cache, singBoxDir, config.Route.RuleSet)
	return errors.Join(alignErr, scope.Close())
}

func alignRemoteRuleSets(cache *cachefile.CacheFile, singBoxDir string, ruleSets []option.RuleSet) error {
	for _, ruleSet := range ruleSets {
		if ruleSet.Type != C.RuleSetTypeRemote || ruleSet.Path == "" {
			continue
		}
		for _, tag := range ruleSet.Tag {
			saved := cache.LoadRuleSet(tag)
			if saved == nil {
				continue
			}
			content, err := os.ReadFile(resolveCorePath(singBoxDir, strings.ReplaceAll(ruleSet.Path, C.RuleSetTagPlaceholder, tag)))
			if errors.Is(err, os.ErrNotExist) {
				continue
			} else if err != nil {
				return fmt.Errorf("读取规则集 %s 本地文件失败: %w", tag, err)
			}
			urlHash := sha256.Sum256([]byte(strings.ReplaceAll(ruleSet.RemoteOptions.URL, C.RuleSetTagPlaceholder, tag)))
			fileHash := hash.MakeHash(content)
			if (len(saved.URLHash) == 0 || bytes.Equal(saved.URLHash, urlHash[:])) && saved.Hash.Equal(fileHash) {
				continue
			}
			if err := cache.SaveRuleSet(tag, &adapter.SavedBinary{Hash: fileHash, URLHash: urlHash[:]}); err != nil {
				return fmt.Errorf("校准规则集 %s 缓存失败: %w", tag, err)
			}
		}
	}
	return nil
}

// resolveCorePath 按核心工作目录（主配置目录）解析配置中的相对路径。
func resolveCorePath(singBoxDir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(singBoxDir, path)
}
