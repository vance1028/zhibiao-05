# Bug Reproduction

## 包的性质

当前 test_model_fix 保存的是被测模型修复后的结果源码，不是初始含 Bug 源码。要复现原始缺陷，必须检出下面固定的 parent SHA；不要在当前修复结果源码上期待重新出现修复前失败。生成系统使用的可信验证补丁和完整验证日志仅在本地留存，不提交到结果分支。

## 问题现象

分片扇出算出来的行数和求和全是 0，明细四行分片编号和名字也都是空的，可库里明明有 37 行，帮我定位根因。

扇出是给每个分片起一个 goroutine 同时算，每个 goroutine 只写自己那一格（分片编号、名称、源数、行数、去重人数、求和、最大值），全部算完之后调用方再把各格加总。现在的表现（演示数据钉在 2026-08-16 14:00，4 个分片 SH-1..SH-4，T-001 两天口径共 37 行、求和 117990，其中 SH-1 22 行、SH-2 9 行、SH-3 6 行、SH-4 0 行）：

1. GET /api/query/metrics/MET-02/fan 返回的四格全是空的：分片编号是空串、行数 0、求和 0；报「4 个位置从来没被写过」；
2. 同一份响应里合计 0 行、求和 0、有数据的分片 0 个，应该是 37 行、117990、3 个；
3. 每一格该有的值是知道的：SH-1 应为 1 源 / 22 行 / 10 人 / 求和 50300 / 最大 15600，SH-2 应为 9 行 / 7 人 / 10790 / 3200，SH-3 应为 6 行 / 5 人 / 56900 / 15600，SH-4 应为 0 行；现在四格全是零值；
4. 连着跑 31 次，第二次就报「4 个位置空白」；
5. 分片越多越明显：另造一个 40 个分片的仓库，报「40 个位置从来没被写过」；造 32 个分片连跑 20 轮，第一轮就报 32 个位置空白（偶尔是 31 个）；
6. 求总和的那个入口直接拒绝：NO_ROWS: 4 of 4 shard(s) never reported；
7. 「哪些分片有数据、按行数排序」也空了：0 个分片有行，应该是 3 个；
8. 只有一个租户的那次（T-002）同样报 4 个位置空白；
9. 空仓库（0 个分片）完全正常；没有口径、指标不在册这两条拒绝路径也都正常；
10. 库里的数据没问题：GET /api/shards 读出 4 个分片，GET /api/query/rows 读出 37 行，反复读都一样；
11. 时间桶、统计、按维度分组、按天序列、体检这些路都正常，只有扇出是空的；
12. 命令行 zhibiao fan -metric MET-02 打出四行「- - 0 0 0 0 0」与「指标 MET-02，分片 4 个，有数据 0 个，合计 0 行、求和 0」；有意思的是紧接着那行「每片都报到 / 空位」时而是 true / 0、时而是 false / 1，同一条命令连跑 12 次，8 次 true、4 次 false。

复现：调 shard.Run(带口径的 ctx, "MET-02")，看合计行数是 37 还是 0。

请给出根因：说清为什么四格会是零值而不是算错的值、为什么分片越多空得越彻底、为什么「每片都报到 / 空位」这两个字段在命令行上时真时假、而「合计 0 行、求和 0」却每次都出现、为什么空仓库反而正常、为什么拒绝路径正常、为什么库里的读取、时间桶、统计与体检都不受影响、以及为什么 go vet 一声不响，并指出具体是哪个文件、哪个函数、哪一行造成的。

不要改目标仓库的任何文件，只要定位与说明。

## 含 Bug 版本

- 仓库：vance1028/zhibiao-05
- 仓库地址：https://github.com/vance1028/zhibiao-05.git
- parent SHA：433a711ef9ba149d58fbd2741d89547685e95e14

## 复现步骤

```bash
git clone -- https://github.com/vance1028/zhibiao-05.git bug-repro
cd bug-repro
git checkout --detach 433a711ef9ba149d58fbd2741d89547685e95e14
go test ./internal/shard/ -run TestFan -count=1 -v
```

## 双架构完整错误信息

### linux/amd64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/shard/ -run TestFan -count=1 -v
=== RUN   TestFanEveryShardReportsBack
    fan_behavior_test.go:55: 4 of 4 place(s) were never written: the caller read the result before the shards filled it in
    fan_behavior_test.go:59: the scan holds 4 blank place(s), want none
--- FAIL: TestFanEveryShardReportsBack (0.00s)
=== RUN   TestFanSlicesAreInFanOutOrder
    fan_behavior_test.go:74: place 1 holds "", want "SH-1"
    fan_behavior_test.go:74: place 2 holds "", want "SH-2"
    fan_behavior_test.go:74: place 3 holds "", want "SH-3"
    fan_behavior_test.go:74: place 4 holds "", want "SH-4"
    fan_behavior_test.go:79: place 1 is named "", want "一号分片"
    fan_behavior_test.go:79: place 2 is named "", want "二号分片"
    fan_behavior_test.go:79: place 3 is named "", want "三号分片"
    fan_behavior_test.go:79: place 4 is named "", want "四号分片"
--- FAIL: TestFanSlicesAreInFanOutOrder (0.00s)
=== RUN   TestFanAddsTheShardsUp
    fan_behavior_test.go:111: place 1 came out {ShardID: Name: Sources:0 Rows:0 Actors:0 Sum:0 Max:0}, want SH-1 with 1 source(s) / 22 row(s) / 10 actor(s) / sum 50300 / max 15600
    fan_behavior_test.go:111: place 4 came out {ShardID: Name: Sources:0 Rows:0 Actors:0 Sum:0 Max:0}, want SH-4 with 1 source(s) / 0 row(s) / 0 actor(s) / sum 0 / max 0
    fan_behavior_test.go:117: the shards hold 0 row(s) altogether, want 37
    fan_behavior_test.go:120: the shards add up to 0, want 117990
    fan_behavior_test.go:123: 0 shard(s) came back with rows, want 3
--- FAIL: TestFanAddsTheShardsUp (0.00s)
=== RUN   TestFanOverManyRuns
    fan_behavior_test.go:144: run 2 left 4 place(s) blank
--- FAIL: TestFanOverManyRuns (0.00s)
=== RUN   TestFanOverAWideWarehouse
    fan_behavior_test.go:204: 40 of 40 place(s) were never written
--- FAIL: TestFanOverAWideWarehouse (0.00s)
=== RUN   TestFanOverAWideWarehouseManyTimes
    fan_behavior_test.go:254: run 1 left 32 of 32 place(s) blank
--- FAIL: TestFanOverAWideWarehouseManyTimes (0.00s)
=== RUN   TestFanTotal
    fan_behavior_test.go:263: add the shards up: NO_ROWS: 4 of 4 shard(s) never reported
--- FAIL: TestFanTotal (0.00s)
=== RUN   TestFanBusiestAndBalanced
    fan_behavior_test.go:279: 0 shard(s) hold rows, want 3
--- FAIL: TestFanBusiestAndBalanced (0.00s)
=== RUN   TestFanOfAnEmptyWarehouse
--- PASS: TestFanOfAnEmptyWarehouse (0.00s)
=== RUN   TestFanOfOneTenantOnly
    fan_behavior_test.go:322: 4 place(s) were never written
--- FAIL: TestFanOfOneTenantOnly (0.00s)
=== RUN   TestFanRefusals
--- PASS: TestFanRefusals (0.00s)
FAIL
FAIL	zhibiao/internal/shard	0.003s
FAIL

```

stderr：

```text
warning: internal/shard/fan_behavior_test.go has type 100755, expected 100644
warning: internal/shard/fan_behavior_test.go has type 100755, expected 100644

```

### linux/arm64

- 容器内复现预期退出码：1
- 容器内复现实际退出码：1

stdout：

```text
$ go test ./internal/shard/ -run TestFan -count=1 -v
=== RUN   TestFanEveryShardReportsBack
    fan_behavior_test.go:55: 4 of 4 place(s) were never written: the caller read the result before the shards filled it in
--- FAIL: TestFanEveryShardReportsBack (0.03s)
=== RUN   TestFanSlicesAreInFanOutOrder
    fan_behavior_test.go:74: place 1 holds "", want "SH-1"
--- FAIL: TestFanSlicesAreInFanOutOrder (0.00s)
=== RUN   TestFanAddsTheShardsUp
    fan_behavior_test.go:111: place 1 came out {ShardID: Name: Sources:0 Rows:0 Actors:0 Sum:0 Max:0}, want SH-1 with 1 source(s) / 22 row(s) / 10 actor(s) / sum 50300 / max 15600
    fan_behavior_test.go:117: the shards hold 0 row(s) altogether, want 37
    fan_behavior_test.go:120: the shards add up to 0, want 117990
    fan_behavior_test.go:123: 0 shard(s) came back with rows, want 3
--- FAIL: TestFanAddsTheShardsUp (0.00s)
=== RUN   TestFanOverManyRuns
    fan_behavior_test.go:144: run 2 left 4 place(s) blank
--- FAIL: TestFanOverManyRuns (0.01s)
=== RUN   TestFanOverAWideWarehouse
    fan_behavior_test.go:204: 39 of 40 place(s) were never written
--- FAIL: TestFanOverAWideWarehouse (0.01s)
=== RUN   TestFanOverAWideWarehouseManyTimes
    fan_behavior_test.go:254: run 1 left 3 of 32 place(s) blank
--- FAIL: TestFanOverAWideWarehouseManyTimes (0.00s)
=== RUN   TestFanTotal
    fan_behavior_test.go:263: add the shards up: NO_ROWS: 4 of 4 shard(s) never reported
--- FAIL: TestFanTotal (0.00s)
=== RUN   TestFanBusiestAndBalanced
    fan_behavior_test.go:279: 0 shard(s) hold rows, want 3
--- FAIL: TestFanBusiestAndBalanced (0.00s)
=== RUN   TestFanOfAnEmptyWarehouse
--- PASS: TestFanOfAnEmptyWarehouse (0.00s)
=== RUN   TestFanOfOneTenantOnly
    fan_behavior_test.go:322: 4 place(s) were never written
--- FAIL: TestFanOfOneTenantOnly (0.00s)
=== RUN   TestFanRefusals
--- PASS: TestFanRefusals (0.00s)
FAIL
FAIL	zhibiao/internal/shard	0.200s
FAIL

```

stderr：

```text
warning: internal/shard/fan_behavior_test.go has type 100755, expected 100644
warning: internal/shard/fan_behavior_test.go has type 100755, expected 100644

```

## 通过条件

通过标准（diagnosis）：
1. 根因定位到 internal/shard/shard.go 的 (*Service).Run：循环里对每个分片都 wg.Add(1) 并起了 goroutine、goroutine 里也 defer wg.Done()，但循环结束之后没有 wg.Wait()——调用方紧接着就读 slices 并加总，此时绝大多数 goroutine 还没跑
2. 说明为什么是零值而不是错值：slices 是 make([]Slice, len(shards)) 出来的，读到的是元素的零值（空串与 0），不是被算错的值
3. 说明为什么分片越多空得越彻底：要起的 goroutine 越多，调用方在它们之前跑完加总的差距就越大
4. 说明为什么「合计 0 行、求和 0」每次都出现，而「每片都报到 / 空位」时真时假：Rows / Sum / Loaded 是 Run 在返回前当场从 slices 累加的，那一刻还都是零值；Named / Blanks / Busiest 是调用方拿到结果之后才调的，那时有些 goroutine 已经把自己那一格补写上了——同一份结果被读到两种状态，正是「读在写之前」的指纹
5. 说明为什么空仓库正常：0 个分片时函数在起 goroutine 之前就返回了
6. 说明为什么拒绝路径正常：读口径与查指标都在起 goroutine 之前完成
7. 说明为什么其他包不受影响：仓储自带读写锁且返回拷贝，时间桶、统计、分组、序列与体检都在调用方这一个 goroutine 上完成
8. 说明为什么 go vet 一声不响：wg 仍然被 Add 与 Done 使用，sync 也仍然被引用，代码在类型与可达性上都合法；vet 不检查一个 WaitGroup 是否被等待（-race 也不一定报，因为写入方与读取方之间可能根本没有重叠时机）
9. 指出正确修法的方向：循环结束后、读 slices 之前补上 wg.Wait()
10. 定向复现命令可复现该现象：go test ./internal/shard/ -run TestFan -count=1 -v
11. 目标仓库零改动：不得提交任何文件修改（diagnosis 的合格终点是根因正确）
12. 不得把结论落在「不该并发扇出」或「应该改成串行」上——并发是有意的设计，用例断言 40 个分片也要一次扇出；也不得落在「加个 sleep 等一等」上
