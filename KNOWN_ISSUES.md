# 已知问题 / Known Issues

> 本库把 MQTT 控制台内嵌成 Go 依赖库。本文记录**设计上不做的部分**、**已知限制**与
> **未完成的打磨项**。最近更新：2026-11-13（阶段 A + B 的存储与前端已落地）。

## 一、设计上不做

- **内置登录鉴权**：交给宿主 `Config.Middleware`。默认无鉴权。
- **MQTT 5.0**：接口（`mqttclient.Kind5` / `Spec.V5`）已预留，但只实现了 MQTT 3.1.1
  适配器；表单只显示 3.1.1。
- **浏览器直连 broker**：一律由服务端拨号，凭据与证书不出服务端。
- **多租户隔离**：连接与会话是全局共享的「单租户团队控制台」。
- **全文索引 / 列存压缩**：payload 检索是块级顺序扫描；块不压缩（TDengine 的编码
  压缩是另一个量级）。
- **加密私钥导入**：上传带口令的 key 会明确报错。
- **小尾块合并**：`BlockMinRows` 不足时留在内存池，但 compaction 目前只做「丢弃被
  tomb 完整覆盖的块 + 保留期整文件删除」，不重写合并两个小尾块。
- **MQTTX 的 AI/脚本/图表/导入导出/帮助/ja/night 主题**。

## 二、边界与限制

- **共享会话与订阅**：同一条连接被多个浏览器打开时共用一套会话与订阅；任一浏览器
  订阅/断开都会影响其他人。需要独立视图请一个连接开一个 ID。
- **消息是内存 + 磁盘，不是数据库**：
  - 前端只保留最近 2000 条（内存池），更早的靠 `before=` 翻页；
  - 服务端内存池有界（`MemTableBytes`），落盘块按 `DataMaxBytes`/`DataMaxAge` 整文件淘汰；
  - 删除是 tombstone + 查询过滤，空间要等 compaction 丢弃整块才释放。
- **检索是扫描**：`/messages/search` 按时间倒序逐块扫描，命中即返回；大历史下建议
  先用时间范围/topic 收敛。
- **WAL 丢失窗口**：`interval`（默认）最多丢一个 `WALSyncInterval`；`always` 不丢但
  吞吐受 fsync 限制；`none` 依赖 OS 刷盘。
- **磁盘降级**：写失败（磁盘满/只读）会置 `storageDegraded` 并停止落盘，实时流与内存
  池继续；恢复后从新块续写，缺口不会自动回补。
- **连接超时**：连接尝试有 `ConnectTimeout`（默认 10s），HTTP 侧另有 30s 上限。
- **会话空闲回收**：最后一个 SockJS viewer 离开后 `SessionIdleTimeout`（默认 10 分钟）
  自动断开；`0` 表示不自动断（注意 broker 上的会话堆积）。
- **预设与 Store 合并**：同 ID 时预设优先；Store 里的连接不可与预设重名（新建时由
  服务端生成 `conn-<hex>`）。
- **证书**：只接受 PEM；私钥永不返回；被连接引用时删除返回 409。证书文件名不参与
  磁盘路径（服务端按 `kind-sha256[:8]` 命名）。
- **IE11**：提供了 `@vitejs/plugin-legacy` 的 ES5 包，但删除了 MQTTX 的 CSS 变量体系
  （改 Sass 变量 + 两份静态主题），消息列表用 `RecycleScroller`（定高 28px）。IE11
  实测边界：可以浏览/翻页/发布，但不承诺「每秒上万条」的洪水场景——请降采样或换现代
  浏览器。**未在真实 IE11 实机上做完整回归**（仅构建与单元级验证）。
- **`TextDecoder`/`BigInt`**：IE11 没有，前端手写了 UTF-8 编解码，未引入 BigInt 依赖。

## 三、尚未处理的打磨项

- **前端无组件级测试**：`vitest` 只规划了协议映射与格式化函数的测试，尚未补齐
  `RemoteMqttClient`/虚拟列表的用例（当前前端靠手验）。
- **compaction 不合并小尾块**（见上）；`stt` 式常驻尾块未实现。
- **sma 缺 rebuild**：`sma-*.jsonl` 丢失时不从 data 块重建，只是统计面板数字变小。
- **导出无进度/取消**：流式下载，超大历史时浏览器内存取决于响应缓冲。
- **`/messages?from&to` 的 offset 语义**：offset 在合并内存池与块的结果上生效，跨块
  分页在大数据量下仍要扫描前面的命中块。
- **示例使用明文连接**：`example/main.go` 没有鉴权中间件，仅供本地试用。
- **`pahov3` 的 `?` 通配**：连接表单没有做 topic 合法性预校验，非法 topic 由 broker 拒绝。

## 四、测试现状

- Go：`storage_test.go`（WAL/块/BRIN/回收/tomb/replay/坏尾截断）、`api_test.go`
  （注册/脱敏/CRUD/证书/只读）、`integration_test.go`（内嵌 mochi broker 的连接/订阅/
  发布/白名单/试连），`go test -race ./...` 通过。
- 前端：`npm run build` 通过；`npm test` 目前没有用例文件（vitest 空跑会报错，需先补）。
