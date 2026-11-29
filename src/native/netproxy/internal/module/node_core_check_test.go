package module

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Fanju6/NetProxy-Magisk/src/native/netproxy/internal/provider"
)

// 只含 WireGuard 端点的节点能通过选项解析；内核未编译 with_wireguard 时只有创建节点才会失败。
const wireGuardNode = `{"outbounds":[],"endpoints":[{"type":"wireguard","tag":"wireguard-udp","address":["10.0.0.2/32"],` +
	`"private_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","peers":[{"address":"192.0.2.1","port":51820,` +
	`"public_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","allowed_ips":["0.0.0.0/0"]}]}]}`

func TestNodeWritesRejectNodesThePackagedCoreCannotCreate(t *testing.T) {
	options := selectionFixture(t)
	options.SingBoxPath = fakeSingBox(t)
	original := nodeCheckWithCore
	t.Cleanup(func() { nodeCheckWithCore = original })
	nodeCheckWithCore = provider.CheckWithCore
	t.Setenv("NETPROXY_FAKE_SING_BOX_FAIL", "1")
	defaultProvider := filepath.Join(options.CatalogRoot, "default", "provider.json")
	before, err := os.ReadFile(defaultProvider)
	if err != nil {
		t.Fatal(err)
	}
	groupsBefore, err := os.ReadDir(options.CatalogRoot)
	if err != nil {
		t.Fatal(err)
	}

	for name, write := range map[string]func() error{
		"导入": func() error {
			_, err := NodeImportContent(t.Context(), options, []byte(wireGuardNode), false)
			return err
		},
		"导入到新本地分组": func() error {
			_, err := NodeAppendContent(t.Context(), options, "", "自建家宽", []byte(wireGuardNode), false)
			return err
		},
		"编辑": func() error {
			_, err := NodeEditContent(t.Context(), options, "default/NODE", []byte(wireGuardNode), false)
			return err
		},
	} {
		if err := write(); err == nil || !strings.Contains(err.Error(), "sing-box 无法创建节点") {
			t.Fatalf("%s: 打包内核无法创建的节点应被拒绝: %v", name, err)
		}
	}
	if after, err := os.ReadFile(defaultProvider); err != nil || string(after) != string(before) {
		t.Fatalf("内核拒绝后 default 分组被修改: %s %v", after, err)
	}
	if groupsAfter, err := os.ReadDir(options.CatalogRoot); err != nil || len(groupsAfter) != len(groupsBefore) {
		t.Fatalf("内核拒绝后留下了空分组: %d -> %d %v", len(groupsBefore), len(groupsAfter), err)
	}
}
