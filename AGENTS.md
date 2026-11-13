# AGENTS.md

面向在本仓库工作的 AI 代理 / 开发者的约定。开始改动前先读本文件和 `KNOWN_ISSUES.md`，
设计与取舍见 `docs/superpowers/plans/`（如有）与 README 的「存储布局」一节。

## 项目定位

把 MQTT 控制台（选择/建立连接、配置、订阅、查看、发布）内嵌成 Go 库：宿主注入
`http.ServeMux` 前缀与连接预设，库用 `paho.mqtt.golang` 持有会话，浏览器走 HTTP +
SockJS。消息存储参考 TDengine 的分层：WAL → 内存池 → 列存块 + BRIN 索引，辅以
sma 预聚合与 tomb 删除。前端基座复制自 `embedRedisClient/redisui/web`。

## 目录

- `mqttui/` —— Go 库
  - `mqttui.go` Config/Connection/Register/前缀/前端注入
  - `api.go` HTTP 端点（连接、证书、会话、消息、导出）
  - `session.go` 会话注册表、状态机、viewer 扇出、发布/订阅
  - `stream.go` SockJS 懒加载 handler、采样/主题过滤
  - `store.go` 存储引擎（WAL→内存池→块、checkpoint、保留策略）
  - `wal.go` / `entry.go` WAL 记录与 replay（CRC32C、坏尾截断）
  - `block.go` 列存块编解码 + BRIN head 索引
  - `sma.go` / `tomb.go` / `memtable.go` / `query.go` / `connstore.go` / `certs.go`
  - `mqttclient/` 叶子接口（核心不 import paho）
  - `pahov3/` paho.mqtt.golang 适配器（MQTT 3.1.1；5.0 预留）
  - `web/` 前端（Vite + Vue2.7 + Element UI），`dist` **必须提交**
- `example/` 示例宿主（最小接入）
- `demo/` Docker 演示：内嵌 mochi-mqtt broker + 控制台 + 演示发布器（mochi 只被
  `demo` 与测试引用，宿主 `go mod tidy` 不会拉取它）
- `Dockerfile` / `docker-compose.yml` 演示镜像（无 Node 阶段，`dist` 已提交）

## 构建与测试

```bash
cd mqttui/web && npm install && npm run build   # 改前端必须重新构建并提交 dist
go build ./... && go test ./... && go test -race ./...
gofmt -l mqttui/ example/                        # 必须为空
```

测试用内嵌 `github.com/mochi-mqtt/server/v2`（仅测试依赖），无需外部 broker。

## 关键约定（容易踩坑）

1. **`mqttui/web/dist` 是提交进仓库的构建产物**，`//go:embed all:web/dist` 在编译期读取。
2. **核心包不 import 任何 MQTT 库**：先改 `mqttclient` 接口，再改 `pahov3` 适配器与测试。
3. **单写者纪律**：只有 `managed.run()` 写 WAL/内存池/块/checkpoint；paho 回调只做
   非阻塞入队（`m.enqueue`）。任何会阻塞的工作都不能放在回调里，否则会拖死 QoS ack。
4. **落盘顺序固定**：`data → head → sma → checkpoint → 删除已覆盖 WAL 段`。改顺序
   等于改崩溃恢复语义，必须同步 `storage_test.go` 的崩溃/坏尾用例。
5. **丢失窗口是产品语义**：`WALSync` 的 `none/interval/always` 与 README 的表格一致，
   改默认值要同时改 README 与 KNOWN_ISSUES。
6. **密码与私钥只写不回显**：连接 DTO 只有 `hasPassword`；证书 API 只给元数据
   （sha256/subject/有效期），任何响应都不能包含私钥内容，日志也不能打印。
7. **前端性能红线**：消息池必须是非响应式的（`src/mqtt/messages.js`），列表用
   `RecycleScroller` 定高 28px，追加按帧批量合并（每帧 ≤ 一批）。不要把消息数组放进
   `Vue.observable`/vuex，也不要在 watcher 里 `JSON.parse(JSON.stringify(所有消息))`。
8. **IE11**：不引入 CSS 自定义属性（用 Sass 变量编译两份主题），不用 `TextDecoder`/
   `BigInt`/`URLSearchParams`/`IntersectionObserver`（已安装 polyfill）；关键布局不用
   flex `gap`、`position: sticky`、CSS `mask`。
9. **主题机制**：`public/static/theme/{light,dark}/index.css` 以 `<link>` 在应用 CSS
   之前加载（`src/main.js` 负责切换），应用样式才能稳定覆盖 Element 默认值。
10. **SockJS handler 懒创建**：连接可在运行时新增，`stream.go` 用
    `map[connID]http.Handler` 缓存 `sockjs.NewHandler`，不能在 `Register` 时按固定
    `{id}` 注册。
11. **鉴权交给宿主**：`Config.Middleware` 包裹前缀下的全部路由（含 SockJS）；库不提供
    登录，也不要把鉴权逻辑塞进库内部。

## 提交规范

- 中文提交信息 + Conventional Commits 前缀，例如 `feat(mqttui): 新增消息时间范围下钻`。
- 前端改动把重建后的 `dist` 一并提交。
- 不要提交 `node_modules/`、`.idea/`、`mqttui-data/`、`mqttui-connections.json`。
