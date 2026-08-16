# zhibiao - 指标分析平台

`zhibiao` 是一个指标分析平台的后端与命令行工具。数据源把原始明细落进仓库;每一行带着租户、
几个维度取值和一个数值。指标定义说明这些数值怎么变成一个数字:计数、去重计数、求和、均值、
分位数、比率。平台按天或按小时把明细切进口径窗口、按维度分组、在分片上并发聚合、检查数据
质量,并出一屏看板。

账本按仓库自己的时区(东八区)记,所以「天」指的是这个时区里的一天。

命令行打印的账本与 HTTP API 提供的是同一份数据。

## 构建与运行

```sh
go build ./...
go vet ./...
go test ./...

go run ./cmd/zhibiao overview
go run ./cmd/zhibiao serve -addr 127.0.0.1:8830
```

## 子命令

| 子命令 | 作用 |
| --- | --- |
| `overview` | 一屏看完整个数仓 |
| `sources` | 数据源接入情况 |
| `metrics` | 指标定义 |
| `dims` | 维度 |
| `tenants` | 租户 |
| `buckets` | 口径窗口切出来的桶(`-grain` / `-days`) |
| `rows` | 原始明细(`-tenant`,需要租户有权限) |
| `work` | 算一个指标(`-metric`) |
| `board` | 看板:把所有指标算一遍(`-tenant`) |
| `daily` | 按天的序列(`-metric`) |
| `hourly` | 按小时的序列(`-metric`) |
| `cut` | 按维度分组(`-metric` / `-dim`) |
| `fan` | 分片扫描(`-metric`) |
| `describe` | 一个指标的全部统计量与末尾几个值 |
| `health` | 当天的数据质量 |
| `quiet` | 已经安静太久的数据源 |
| `serve` | 启动 HTTP API(`-addr`) |
| `version` / `help` | 版本与帮助 |

## HTTP 路由

只读,不需要口径:

| 方法 | 路径 |
| --- | --- |
| GET | `/healthz` |
| GET | `/api/sources`(`?state=` `?shard_id=` `?feeding=1`)、`/api/sources/{id}` |
| GET | `/api/metrics`(`?kind=` `?source_id=`)、`/api/metrics/{id}` |
| GET | `/api/dims`、`/api/dims/{id}` |
| GET | `/api/tenants`、`/api/shards` |
| GET | `/api/buckets`(`?grain=` `?days=`) |
| GET | `/api/report/overview` `sources` `metrics` `dims` `tenants` `health` `quiet` |

需要口径(`X-Actor` 与 `X-Tenant` 头,`?days=` 可选):

| 方法 | 路径 | 作用 |
| --- | --- | --- |
| GET | `/api/query/rows` | 原始明细,只给有权限的租户 |
| GET | `/api/query/metrics/{id}` | 算一个指标 |
| GET | `/api/query/metrics/{id}/describe` | 全部统计量与末尾几个值 |
| GET | `/api/query/metrics/{id}/series`(`?grain=`) | 按桶的序列 |
| GET | `/api/query/metrics/{id}/cut`(`?dim_id=`) | 按维度分组 |
| GET | `/api/query/metrics/{id}/fan` | 分片扫描 |
| GET | `/api/query/board` | 看板 |

缺少 `X-Actor` 或 `X-Tenant` 时返回 403 与 `NO_SCOPE`。这两个头只是说明谁在问、看谁的数据,
不是身份验证;服务本身无鉴权,仅供本地与容器内使用。

```sh
curl -s localhost:8830/api/report/overview
curl -s 'localhost:8830/api/buckets?grain=day&days=2'
curl -s -H 'X-Actor: ops-1' -H 'X-Tenant: T-001' localhost:8830/api/query/board
curl -s -H 'X-Actor: ops-1' -H 'X-Tenant: T-001' \
  'localhost:8830/api/query/metrics/MET-02/series?grain=day'
curl -s -H 'X-Actor: ops-1' -H 'X-Tenant: T-001' \
  'localhost:8830/api/query/metrics/MET-02/cut?dim_id=channel'
```

## 包结构

| 包 | 职责 |
| --- | --- |
| `internal/errs` | 错误码、哨兵与 `Wrap`,以及按码判断两个失败是否同类 |
| `internal/model` | 数据源、维度、指标、明细、租户、分片等领域类型与时刻工具 |
| `internal/store` | 内存仓储,按标识符排序返回,读写都是拷贝 |
| `internal/window` | 把时间切成天或小时的桶,并把明细归入桶 |
| `internal/stat` | 计数、求和、均值、中位数、分位数、直方图 |
| `internal/scope` | 一次查询的口径,挂在调用方的 context 上 |
| `internal/query` | 按口径算指标、按维度分组、按桶出序列 |
| `internal/shard` | 在每个分片上并发聚合再汇总 |
| `internal/quality` | 检查明细并把同类问题折成一行 |
| `internal/report` | 汇总成总览与各类报表 |
| `internal/api` | HTTP 路由与视图 |
| `internal/seed` | 演示数据集 |
| `cmd/zhibiao` | 命令行与 `serve` 入口 |

## 演示数据集

`internal/seed` 载入 2026-08-16 14:00 这一刻的账本:4 个数据源(SRC-01 App 埋点、
SRC-02 Web 埋点、SRC-03 支付回执、SRC-04 客服工单;前三个接入中,SRC-04 已暂停;
**SRC-03 最后一次落库是当天 06:10,已经安静了 7 个多小时**),分别落在 4 个分片上;
3 个维度(渠道、地区、设备);7 个指标,其中 **MET-07 当初写下来时没填分位点,所以算不出来**;
2 个租户(T-001 主站可看原始明细、T-002 小程序不可);44 行明细,跨 2026-08-15 与 2026-08-16
两天,T-001 有 37 行、T-002 有 7 行。

**其中 9 行落在 2026-08-16 的 00:00 到 08:00 之间**,这是东八区的仓库在按天归档时最容易出错
的一段;另有 5 行本身有问题:E-0039 没有行为人、E-0040 没有任何维度、E-0041 数值为负、
E-0042 与 E-0017 是同一分钟同一行为人的重复行,加上 SRC-03 的 5 行来自已经安静太久的数据源。

## 容器

```sh
docker build --platform linux/amd64 --target verify -t zhibiao-verify .
docker build --platform linux/amd64 --target runtime -t zhibiao .
docker run --rm zhibiao overview
docker run --rm -p 8830:8830 zhibiao serve -addr 0.0.0.0:8830
```

`verify` 阶段跑 `gofmt` 检查、`go vet ./...` 与 `go test ./...`;`runtime` 阶段是一个
`scratch` 镜像,只有静态链接的二进制,以非 root 身份运行。
