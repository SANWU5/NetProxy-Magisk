package subscription

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"encoding/json/jsontext"
	json "encoding/json/v2"

	"github.com/Fanju6/NetProxy-Magisk/src/native/netproxy/internal/catalog"
	"github.com/Fanju6/NetProxy-Magisk/src/native/netproxy/internal/provider"
)

var fakeSingBoxBuild struct {
	sync.Once
	path string
	err  error
}

func fakeSingBox(t *testing.T) string {
	t.Helper()
	fakeSingBoxBuild.Do(func() {
		_, file, _, ok := runtime.Caller(0)
		if !ok {
			fakeSingBoxBuild.err = errors.New("无法定位订阅测试目录")
			return
		}
		directory, err := os.MkdirTemp("", "netproxy-subscription-fake-sing-box-")
		if err != nil {
			fakeSingBoxBuild.err = err
			return
		}
		fakeSingBoxBuild.path = filepath.Join(directory, "sing-box")
		if runtime.GOOS == "windows" {
			fakeSingBoxBuild.path += ".exe"
		}
		command := exec.Command("go", "build", "-o", fakeSingBoxBuild.path, "./testdata/fake-sing-box")
		command.Dir = filepath.Dir(file)
		if output, err := command.CombinedOutput(); err != nil {
			fakeSingBoxBuild.err = errors.New(string(output))
		}
	})
	if fakeSingBoxBuild.err != nil {
		t.Fatal(fakeSingBoxBuild.err)
	}
	return fakeSingBoxBuild.path
}

func fakeCoreCheck(t *testing.T) func(context.Context, provider.Document) error {
	singBoxPath := fakeSingBox(t)
	return func(ctx context.Context, document provider.Document) error {
		return provider.CheckWithCore(ctx, singBoxPath, document)
	}
}

// 只含 WireGuard 端点的订阅能通过选项解析；内核未编译 with_wireguard 时只有创建节点才会失败。
const wireGuardSubscription = `{"outbounds":[],"endpoints":[{"type":"wireguard","tag":"wireguard-udp","address":["10.0.0.2/32"],` +
	`"private_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","peers":[{"address":"192.0.2.1","port":51820,` +
	`"public_key":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","allowed_ips":["0.0.0.0/0"]}]}]}`

func prepareCoreCheckFixture(t *testing.T) (root, providerPath string, oldProvider []byte) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(wireGuardSubscription))
	}))
	t.Cleanup(server.Close)
	root = t.TempDir()
	groupDir := filepath.Join(root, "wireguard")
	if err := os.MkdirAll(groupDir, 0o700); err != nil {
		t.Fatal(err)
	}
	metadata := catalog.Metadata{Schema: 1, ID: "wireguard", Name: "WireGuard", Type: "subscription", URL: server.URL, Timeout: 5}
	if err := catalog.SaveMetadataAtomic(context.Background(), filepath.Join(groupDir, "meta.json"), metadata); err != nil {
		t.Fatal(err)
	}
	oldProvider = []byte("{\"outbounds\":[{\"type\":\"socks\",\"tag\":\"old-node\",\"server\":\"127.0.0.1\",\"server_port\":1080}]}\n")
	providerPath = filepath.Join(groupDir, "provider.json")
	if err := provider.WriteAtomic(providerPath, oldProvider, 0o600); err != nil {
		t.Fatal(err)
	}
	return root, providerPath, oldProvider
}

func TestUpdateRejectsNodesTheCoreCannotCreate(t *testing.T) {
	root, providerPath, oldProvider := prepareCoreCheckFixture(t)
	checked := filepath.Join(t.TempDir(), "check.json")
	t.Setenv("NETPROXY_FAKE_SING_BOX_STDIN", checked)
	t.Setenv("NETPROXY_FAKE_SING_BOX_FAIL", "FATAL[0000] initialize endpoint[0]: WireGuard is not included in this build, rebuild with -tags with_wireguard")

	result, err := Update(context.Background(), UpdateOptions{Root: root, GroupID: "wireguard", CheckNodes: fakeCoreCheck(t), Now: time.Unix(1700000000, 0)})
	subscriptionErr, ok := errors.AsType[*Error](err)
	if !ok || subscriptionErr.Code != "provider.core_rejected" || result.Persisted {
		t.Fatalf("内核无法创建的节点应在持久化前被拒绝: %+v %v", result, err)
	}
	data, _ := subscriptionErr.Data.(map[string]any)
	if cause, _ := data["cause"].(string); !strings.Contains(cause, "WireGuard is not included in this build") {
		t.Fatalf("错误未保留内核原因: %#v", subscriptionErr.Data)
	}
	if current, err := os.ReadFile(providerPath); err != nil || string(current) != string(oldProvider) {
		t.Fatalf("内核拒绝后旧 Provider 被覆盖: %s %v", current, err)
	}

	// sing-box check 不启动 Provider，节点必须作为顶层端点交给内核才会被创建。
	content, err := os.ReadFile(checked)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Providers jsontext.Value `json:"providers"`
		Endpoints []struct {
			Type string `json:"type"`
			Tag  string `json:"tag"`
		} `json:"endpoints"`
	}
	if err := json.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Providers) != 0 || len(config.Endpoints) != 1 || config.Endpoints[0].Type != "wireguard" || config.Endpoints[0].Tag != "wireguard-udp" {
		t.Fatalf("内核检查配置没有展开订阅节点: %s", content)
	}
}

func TestUpdatePersistsNodesTheCoreAccepts(t *testing.T) {
	root, providerPath, _ := prepareCoreCheckFixture(t)

	result, err := Update(context.Background(), UpdateOptions{Root: root, GroupID: "wireguard", CheckNodes: fakeCoreCheck(t), Now: time.Unix(1700000000, 0)})
	if err != nil || !result.Persisted || result.NodeCount != 1 {
		t.Fatalf("内核接受的节点应正常提交: %+v %v", result, err)
	}
	if found, err := provider.FileContainsTag(context.Background(), providerPath, "wireguard-udp"); err != nil || !found {
		t.Fatalf("新 Provider 未提交: %v %v", found, err)
	}
}
