package provider

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/sagernet/sing-box/option"
	SJSON "github.com/sagernet/sing/common/json"
)

// CheckWithCore 让模块打包的 sing-box 创建文档中的全部节点。
// sing-box check 不启动 Provider，Provider 内的节点在核心启动时才创建：内核未编译的协议
// （例如缺少 with_wireguard 时的 WireGuard 端点）能通过运行时 check，却会在启动或重载时让整个核心退出。
// 因此把节点展开为顶层出站与端点，单独交给 check 创建。
func CheckWithCore(ctx context.Context, singBoxPath string, document Document) error {
	content, err := SJSON.MarshalContext(Context(ctx), struct {
		Log       option.LogOptions `json:"log"`
		Outbounds []option.Outbound `json:"outbounds,omitempty"`
		Endpoints []option.Endpoint `json:"endpoints,omitempty"`
	}{Log: option.LogOptions{Disabled: true}, Outbounds: document.Outbounds, Endpoints: document.Endpoints})
	if err != nil {
		return err
	}
	command := exec.CommandContext(ctx, singBoxPath, "check", "--disable-color", "-c", "stdin")
	command.Stdin = bytes.NewReader(content)
	if output, err := command.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("sing-box 无法创建节点: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}
