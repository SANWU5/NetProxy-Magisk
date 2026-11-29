package module

import (
	json "encoding/json/v2"
	"os"
	"testing"

	"encoding/json/jsontext"
)

// 本机接管 IPv6 且未开启链式时，应用按 AAAA 记录发起的连接以 IPv6 地址进入代理；
// 只有 IPv4 出口的节点（例如只配置 IPv4 地址的 WireGuard）无法转发，双栈网站在浏览器中打不开。
func TestPrepareRoutesPublicIPv6BySniffedDomainWithoutChain(t *testing.T) {
	options := ipv6GuardFixture(t, `{"enabled": true, "ipv6": true}`)
	prepared, err := Prepare(t.Context(), options, false)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(prepared.Route)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Route struct {
			Rules []map[string]jsontext.Value `json:"rules"`
		} `json:"route"`
	}
	if err := json.Unmarshal(content, &document); err != nil {
		t.Fatalf("策略路由不是有效 JSON: %s %v", content, err)
	}
	rules := document.Route.Rules
	if len(rules) != 2 || string(rules[0]["action"]) != `"sniff"` || string(rules[1]["action"]) != `"sniff-override-destination"` {
		t.Fatalf("应先嗅探，再把 IPv6 连接改用嗅探到的域名: %s", content)
	}
	var match []map[string]jsontext.Value
	if err := json.Unmarshal(rules[1]["rules"], &match); err != nil || len(match) != 2 ||
		string(match[0]["ip_version"]) != "6" || string(match[1]["ip_is_private"]) != "true" || string(match[1]["invert"]) != "true" {
		t.Fatalf("只改写公网 IPv6，私网 IPv6 继续按主配置直连: %s %v", content, err)
	}
	assertLeadingFragments(t, options, prepared, prepared.Route)
}
