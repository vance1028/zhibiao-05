# BENZHI_README

## 项目说明

- 项目：vance1028/zhibiao-05
- 项目用途：zhibiao 是一个指标分析平台的后端与命令行工具。数据源把原始明细落进仓库;每一行带着租户、 几个维度取值和一个数值。指标定义说明这些数值怎么变成一个数字:计数、去重计数、求和、均值、 分位数、比率。平台按天或按小时把明细切进口径窗口、按维度分组、在分片上并发聚合、检查数据 质量,并出一屏看板。
- Go 工具链：`golang:1.22`
- 前端工具链：无

## 标准构建、运行和测试命令

进入容器后执行：

```bash
# 编译
cd '/app' && GOTOOLCHAIN=local go build ./...

# 启动
cd '/app' && GOTOOLCHAIN=local go run ./cmd/zhibiao

# 测试
cd '/app' && GOTOOLCHAIN=local go test ./...
```

## Docker 构建和进入容器

```bash
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh benzhi-task-75-amd64 linux/amd64
./build_benzhi_docker.sh benzhi-task-75-arm64 linux/arm64
docker run -it benzhi-task-75-amd64:latest
docker run -it --platform linux/arm64 benzhi-task-75-arm64:latest
```

## 题目验证命令

1. 预期退出码 1：`go test ./internal/shard/ -run TestFan -count=1 -v`

## Bug 复现

Bug 现象、触发步骤和完整错误信息见 `BUG_REPRO.md`。
