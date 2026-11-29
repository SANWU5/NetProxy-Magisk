package module

// ipv6DomainOverlay 是未开启链式时的策略路由：经代理的公网 IPv6 连接改用嗅探到的域名作为目标。
//
// 本机接管 IPv6 时，应用按 AAAA 记录发起的 IPv6 连接先在本地被接住，应用以为已连上，不会回退 IPv4；
// 出站没有 IPv6 出口时（只配置 IPv4 地址的 WireGuard 节点、只有 IPv4 的代理服务器），连接在握手时被重置，
// 表现为谷歌等双栈网站在浏览器中打不开。改用域名（TLS SNI、HTTP Host、QUIC）后由出站自己解析。
// 私网 IPv6 不改写，继续按主配置的私有地址规则直连；没有嗅探到域名的连接保持原样；
// 主配置随后的 sniff 会因已嗅探而跳过。开启链式时由链式策略路由提供同样的改写。
const ipv6DomainOverlay = `{
  "route": {
    "rules": [
      {
        "action": "sniff"
      },
      {
        "type": "logical",
        "mode": "and",
        "rules": [
          {
            "ip_version": 6
          },
          {
            "ip_is_private": true,
            "invert": true
          }
        ],
        "action": "sniff-override-destination"
      }
    ]
  }
}
`
