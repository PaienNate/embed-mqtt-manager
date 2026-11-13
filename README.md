# embedMqttClient

把 MQTT 控制台（选择/建立连接、配置、订阅、查看与发布）内嵌进 Go 程序的库：
宿主在自己的 `http.ServeMux` 前缀下挂上 UI，库用 `paho.mqtt.golang` 持有 broker
会话，消息经 **WAL → 内存池 → 列存块 + BRIN 索引** 分层落盘，浏览器通过
HTTP + SockJS 查看。

前端从 [embedRedisClient](../embedRedisClient) 的 `redisui/web` 复制而来（同一套
Vite + Vue 2.7 + Element UI + IE11 legacy 基座），MQTT 的视图按 redisui 的设计
语言实现；连接/订阅/消息/发布的交互参考 MQTTX（只借鉴交互，不引入其工程）。

## 特性

- **宿主注入预设**（只读）或 UI 内新建（JSON 文件 Store），密码只写不回显。
- **服务端持有会话**：浏览器不直连 broker，支持 `tcp/tls/ws/wss`，凭据与证书不出服务端。
- **TLS 证书上传**：CA / 客户端证书 / 私钥，x509 校验、0600 落盘、元数据（subject/有效期/SHA256）可见，**私钥永不回显**。
- **消息存储**（可选 `DataDir`）：
  - WAL 顺序追加（CRC32C）+ `sync` 策略（`none` / `interval` / `always`）+ checkpoint 驱动回收；
  - 有界内存池 → 不可变列存块（seq/ts/flags/qos/topicId/payloadOff 列 + payload 区）；
  - BRIN 式 `head` 索引（每块时间/序号范围 + 偏移），时间范围查询只读命中块；
  - `sma` 预聚合（每块每 topic 计数/字节）供统计面板，不解 payload；
  - `tomb` 区间删除 + compaction 丢弃被完整覆盖的块；
  - 启动 replay 重建内存池并截断坏尾。
- **SockJS 单通道**：状态、消息、每秒统计、丢弃告警；支持 `sample` 采样与 `topics` 主题过滤。
- **前端**：定高虚拟列表（`vue-virtual-scroller`）、非响应式消息池、批量合并渲染、服务端分页/检索/导出。

## 快速开始

```bash
go run ./example          # http://127.0.0.1:8099/mqttui/
```

```go
store, _ := mqttui.NewFileStore("mqttui-connections.json")
mux := http.NewServeMux()
err := mqttui.Register(mux, mqttui.Config{
    Prefix: "/mqttui",
    Sessions: []mqttui.Connection{{
        ID: "local", Name: "local broker", Enabled: true,
        Spec: mqttclient.Spec{Kind: mqttclient.Kind311, Broker: "tcp://127.0.0.1:1883"},
    }},
    Store:   store,
    DataDir: "mqttui-data",   // 空 = 只用内存（重启即丢）
    Middleware: authMiddleware,
})
http.ListenAndServe(":8099", mux)
```

## Docker 演示

`demo/` 把 **mochi-mqtt broker + 控制台 + 演示发布器** 打包进一个静态二进制，
一个容器就能看完整链路（构建产物 `dist` 已提交，镜像不需要 Node）：

```bash
docker compose up --build -d      # 首次构建约 1~2 分钟
# 控制台: http://127.0.0.1:8099/mqttui/
# broker: 127.0.0.1:1883（外部 MQTT 客户端可直接连）
docker compose logs -f mqttui     # 看启动日志
docker compose down -v            # 连数据卷一起清理
```

打开页面后：左侧预设 `built-in broker`（只读，已自带 `demo/#` 订阅）→ 点「连接」→
即可看到 `demo/sensor-*/telemetry`（每 2 秒）、`demo/notice`（每 10 秒）、
`demo/binary`（二进制 payload，用 Hex 视图）与 retained 的 `demo/status`。

| 环境变量 | 默认 | 说明 |
| --- | --- | --- |
| `MQTTUI_ADDR` | `0.0.0.0:8099` | 控制台监听地址（改了要同步 healthcheck） |
| `MQTT_BROKER_ADDR` | `0.0.0.0:1883` | 内嵌 broker 监听地址 |
| `DATA_DIR` | `/data` | 连接配置 + WAL/列存块的根目录 |
| `PRESET_BROKER` | 由 broker 地址推导的 loopback URI | UI 实际拨号的 broker 地址 |
| `DEMO_PUBLISH` | `1` | 设为 `0` 关闭演示流量 |

不想用 compose 也可以：

```bash
docker build -t embed-mqtt-client:demo .
docker run -d --name mqttui-demo -p 8099:8099 -p 1883:1883 -v mqttui-data:/data embed-mqtt-client:demo
```

## 压测演示（性能 HUD）

demo 镜像内置压测接口与页面 HUD：

- 左侧文字按钮「性能」打开 HUD：FPS、DOM 节点数、JS 堆、UI 每秒接收、服务端每秒接收、
  丢弃（服务端 / UI）、存储文件数与体积、内存池条数。
- HUD 内置三档压测：`3K/s 小包`（1KB）、`1K/s 混合`（2KB + 每 100 条 512KB）、
  `300/s 大包`（每 10 条 512KB，约 16MB/s），另有「停止压测」。
- 也可直接调用接口（仅 demo 宿主提供，非 demo 宿主会返回 404，HUD 会提示）：

```bash
curl -X POST localhost:8099/demo/load -H 'Content-Type: application/json' \
     -d '{"rate":3000,"smallBytes":1024,"bigBytes":0,"bigEvery":0}'
curl localhost:8099/demo/load          # 状态
curl -X DELETE localhost:8099/demo/load # 停止
```

- 开机自启：`LOAD_RATE` / `LOAD_SMALL_BYTES` / `LOAD_BIG_BYTES` / `LOAD_BIG_EVERY`。
- 高码率下把消息工具栏的「采样」调到 1/10 或 1/100：只降低浏览器渲染频率，服务端仍全量
  落盘；「最大 Payload 显示大小」控制单条渲染上限（默认 64KB）。

## 配置要点

| 字段 | 默认 | 说明 |
| --- | --- | --- |
| `Prefix` | `/mqttui` | 挂载前缀；`/` 会被拒绝 |
| `Sessions` | 空 | 宿主注入的只读连接预设 |
| `Store` | nil | nil = 只读预设模式，UI 隐藏新建/编辑 |
| `DataDir` | 空 | 空 = 纯内存；非空启用 WAL + 列存块 |
| `WALSync` | `interval` | `none`/`interval`/`always`，见下方丢失窗口 |
| `WALSyncInterval` | 200ms | interval 模式的组提交周期 |
| `MemTableBytes` | 64 MiB | 内存池上限，达到即 seal 成块 |
| `BlockMaxRows` / `BlockMinRows` | 4096 / 128 | 块行数上限 / 最小落盘行数 |
| `DataMaxBytes` / `DataMaxAge` | 2 GiB / 7d | 历史保留，按整文件删除 |
| `SesselionIdleTimeout` → `SessionIdleTimeout` | 10m | 无 viewer 后自动断开，0 = 不自动断 |
| `ReadOnly` | false | 禁 connect/disconnect/subscribe/publish/删除 |
| `AllowSubscribe` / `AllowPublish` | nil | MQTT 通配白名单，nil = 不限 |
| `TLSDir` | `<DataDir>/tls` | 证书目录，空则禁用上传 |
| `Middleware` | nil | **唯一鉴权入口**（库本身没有登录） |

### 丢失窗口（写进运维手册）

| `WALSync` | 语义 | 进程崩机最多丢 |
| --- | --- | --- |
| `none` | 只 write，依赖 OS 刷盘 | 一个 OS 刷盘周期（不可控） |
| `interval`（默认） | 每 `WALSyncInterval` 组提交 fsync | 一个窗口内的消息 |
| `always` | 每批写后 fsync | 不丢（吞吐受 fsync 限制） |

## HTTP API

前缀 `{prefix}`，全部 JSON；错误 `{"error":"..."}`；POST/PUT 强制 `application/json`。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/connections` | 预设 + Store，含 state/hasPassword |
| POST | `/api/connections` | 新建（需 Store） |
| GET/PUT/DELETE | `/api/connections/{id}` | 读取/更新/删除（预设只读） |
| POST | `/api/connections/test` | 用未保存配置试连 |
| GET/POST | `/api/tls/certs` | 证书列表 / 上传（base64 或 multipart） |
| GET/DELETE | `/api/tls/certs/{id}` | 元数据 / 删除（被引用 409） |
| POST | `/api/mqtt/{id}/connect` · `/disconnect` | 建立/断开会话 |
| GET | `/api/mqtt/{id}/status` | 状态 + 订阅 + 存储统计 |
| POST | `/api/mqtt/{id}/subscribe` · `/unsubscribe` | 订阅管理 |
| POST | `/api/mqtt/{id}/publish` | `{"topic","payload","encoding":"utf8|base64","qos","retain"}` |
| GET | `/api/mqtt/{id}/messages?before=&after=&limit=` | 游标翻页 / 断档补齐 |
| GET | `/api/mqtt/{id}/messages?from=&to=&limit=&offset=` | 时间范围下钻 |
| GET | `/api/mqtt/{id}/messages/search?topic=&payload=&limit=` | 扫描检索 |
| GET | `/api/mqtt/{id}/messages/export?from=&to=` | 流式 NDJSON |
| DELETE | `/api/mqtt/{id}/messages?all=1` 或 `?from=&to=` | 清空 / 区间删除 |
| GET | `/api/mqtt/{id}/stream?sample=&topics=` | SockJS：status/message/stats/overflow |

## 存储布局

```
<DataDir>/<connID>/
├── meta/checkpoint.json
├── wal/wal-000001.log
└── data/fg-000001/{data-000001.col, head-000001.idx, sma-000001.jsonl}
```

写入顺序固定为 `data → head → sma → checkpoint → 回收 WAL 段`，任何一步崩机都能
从 WAL 补齐；只有 checkpoint 之前的记录会被回收。

## 构建

```bash
cd mqttui/web && npm install && npm run build   # dist 必须提交
go build ./... && go test ./... && go test -race ./...
gofmt -l mqttui/ example/                        # 必须为空
```

## 鉴权

库不做登录。宿主用 `Config.Middleware` 包裹前缀下所有路由（含 SockJS）。浏览器页面
导航无法带 `Authorization` 头，示例用 cookie/session。

## 许可与来源

见 `NOTICE`：基座来自 embedRedisClient/ARDM（MIT），交互参考 MQTTX（Apache-2.0），
broker 客户端为 paho.mqtt.golang（EPL-2.0/EDL-1.0）。
