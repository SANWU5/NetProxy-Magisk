// fake-sing-box 记录 check 从标准输入收到的配置，并按环境变量模拟内核拒绝创建节点。
package main

import (
	"fmt"
	"io"
	"os"
	"slices"
)

func main() {
	if !slices.Equal(os.Args[1:], []string{"check", "--disable-color", "-c", "stdin"}) {
		fmt.Fprintln(os.Stderr, "unexpected arguments:", os.Args[1:])
		os.Exit(2)
	}
	content, err := io.ReadAll(os.Stdin)
	if err != nil {
		panic(err)
	}
	if path := os.Getenv("NETPROXY_FAKE_SING_BOX_STDIN"); path != "" {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			panic(err)
		}
	}
	if message := os.Getenv("NETPROXY_FAKE_SING_BOX_FAIL"); message != "" {
		fmt.Fprintln(os.Stderr, message)
		os.Exit(1)
	}
}
