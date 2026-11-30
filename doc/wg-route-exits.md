# Hub 出口路由

在 Hubs 的“出口”中选择同一 Hub 下的 site/device，每组填写多个 IPv4 CIDR，可设发布开关和 MTU（留空或 0 使用默认，显式值范围 576–9000）。设备只提供“接受下发路由”开关，出口设备不会收到指回自己所负责前缀的路由。

## API 与兼容

`PUT /api/admin/wg-hubs/:id` 接收 `route_exits` 数组，每项包含 `site_id`、`device_id`、`cidrs`、`enabled` 和可选 `mtu`。空数组撤回新策略，省略保持现状；仅更新路由不会清空 Hub 的 label/endpoint。重复启用前缀、mesh 重叠、错误设备归属及默认路由均被拒绝。

`PUT /api/admin/wg-devices/:id` 接收 `accept_routes: true/false`。NULL 保持既有 `egress_hub_id` 行为；显式开关切换到新策略。旧 `egress_hub_id` 更新仍可恢复旧模式。发布新策略不会扩展旧模式设备的路由范围。

设备 peer 响应附加 `route_settings: [{cidr, mtu}]`，网关 peer 可附加 `allow_related_icmp: true`；Hub 的对应出口 peer 获得出口 CIDR。客户端需支持这些可选字段，才能应用路由 MTU 和接收转发途中的 ICMP 错误。普通 LAN 直连 peer 不继承出口前缀。

## 范围与验证

此版本支持同一 Hub 下的 IPv4 主机/子网路由；默认路由继续使用旧机制。出口必须已配置转发、上游、回程或 NAT。发布策略不负责配置这些能力。多个出口的独立真实设备转发和浏览器交互仍需后续验收。

运行 `go test -race ./...`、`go vet ./...` 和 UI 目录的 `npm run build`。可选 PostgreSQL HTTP 集成测试需要先在专用测试库应用 `scripts/migrate/wg-schema.sql`，再设置 `WG_ROUTE_TEST_DSN` 运行 `go test ./internal/wg -run TestRouteExitDBIntegration -v`。测试只创建临时表并写入合成数据；连接的 search_path 固定为 pg_temp，重连丢失临时表后会失败，不会改写持久表。
