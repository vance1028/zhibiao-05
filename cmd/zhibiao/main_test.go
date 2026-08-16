package main

import (
	"bytes"
	"strings"
	"testing"
)

func output(t *testing.T, args ...string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := run(args, &buf); err != nil {
		t.Fatalf("zhibiao %s: %v", strings.Join(args, " "), err)
	}
	return buf.String()
}

func TestVersionAndHelp(t *testing.T) {
	if got := output(t, "version"); !strings.Contains(got, Version) {
		t.Errorf("version printed %q", got)
	}
	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}, {}} {
		got := output(t, args...)
		for _, want := range []string{"overview", "daily", "fan", "health", "serve"} {
			if !strings.Contains(got, want) {
				t.Errorf("help does not mention %q", want)
			}
		}
	}
}

func TestUnknownSubcommand(t *testing.T) {
	var buf bytes.Buffer
	if err := run([]string{"nonsense"}, &buf); err == nil {
		t.Error("an unknown subcommand was accepted")
	}
}

func TestOverviewCommand(t *testing.T) {
	got := output(t, "overview")
	for _, want := range []string{
		"台账时刻 2026-08-16 14:00",
		"数据源 4 个，接入中 3 个，已安静 1 个，分片 4 个",
		"维度 3 个，指标 7 个，可计算 6 个，租户 2 家",
		"明细 44 行，覆盖 2 天，从 2026-08-15 10:05 到 2026-08-16 13:55",
		"当天 36 行，其中有问题 9 行，问题 4 类",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the overview does not carry %q:\n%s", want, got)
		}
	}
}

func TestCatalogueCommands(t *testing.T) {
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"sources"}, []string{"SRC-01", "App 埋点", "SRC-03", "支付回执", "已暂停"}},
		{[]string{"metrics"}, []string{"MET-01", "活跃用户数", "MET-07", "待定分位数", "分位数"}},
		{[]string{"dims"}, []string{"channel", "渠道", "region", "device", "应用商店"}},
		{[]string{"tenants"}, []string{"T-001", "主站", "T-002", "小程序"}},
	} {
		got := output(t, c.args...)
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s does not carry %q:\n%s", strings.Join(c.args, " "), want, got)
			}
		}
	}
}

func TestBucketsCommand(t *testing.T) {
	got := output(t, "buckets")
	for _, want := range []string{
		"2026-08-15", "2026-08-16",
		"2026-08-15 00:00", "2026-08-16 00:00", "2026-08-17 00:00",
		"口径 天，2026-08-15 00:00 ~ 2026-08-17 00:00，共 2 桶，跨 2 天",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the buckets do not carry %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "2026-08-14") {
		t.Errorf("a two day span reached back to the fourteenth:\n%s", got)
	}
	if strings.Contains(got, "08:00") {
		t.Errorf("a day bucket opens at 08:00:\n%s", got)
	}

	hourly := output(t, "buckets", "-grain", "hour", "-days", "1")
	if !strings.Contains(hourly, "共 24 桶，跨 1 天") {
		t.Errorf("one day by hour did not give 24 buckets:\n%s", hourly)
	}
}

func TestRowsCommand(t *testing.T) {
	got := output(t, "rows")
	for _, want := range []string{
		"E-0001", "E-0009", "E-0043",
		"口径 T-001 2026-08-15 00:00~2026-08-17 00:00，共 37 行",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the rows do not carry %q:\n%s", want, got)
		}
	}

	var buf bytes.Buffer
	if err := run([]string{"rows", "-tenant", "T-002"}, &buf); err == nil {
		t.Error("a tenant that may not see raw rows was given them")
	}
}

func TestWorkCommand(t *testing.T) {
	for _, c := range []struct {
		metric string
		want   string
	}{
		{"MET-01", "MET-01 活跃用户数（unique）"},
		{"MET-02", "22 次，读了 22 行"},
		{"MET-03", "56900 元，读了 6 行"},
		{"MET-05", "3200 毫秒，读了 9 行"},
	} {
		got := output(t, "work", "-metric", c.metric)
		if !strings.Contains(got, c.want) {
			t.Errorf("working %s out does not carry %q:\n%s", c.metric, c.want, got)
		}
	}

	var buf bytes.Buffer
	if err := run([]string{"work"}, &buf); err == nil {
		t.Error("working out with no metric was accepted")
	}
	if err := run([]string{"work", "-metric", "MET-07"}, &buf); err == nil {
		t.Error("a metric that cannot be worked out was accepted")
	}
}

func TestBoardCommand(t *testing.T) {
	got := output(t, "board")
	for _, want := range []string{
		"MET-01", "MET-06", "56900",
		"口径 T-001 2026-08-15 00:00~2026-08-17 00:00，算出 6 个指标",
		"未算出 NOT_AGGREGATABLE 1 个",
		"未算出 1 类",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the board does not carry %q:\n%s", want, got)
		}
	}
}

func TestDailyCommand(t *testing.T) {
	got := output(t, "daily", "-metric", "MET-02")
	for _, want := range []string{
		"2026-08-15  5   5",
		"2026-08-16  17  17",
		"指标 MET-02，口径 day，共 2 桶，读了 22 行，落在桶外 0 行",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the day series does not carry %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "2026-08-14") {
		t.Errorf("the day series reached back to the fourteenth:\n%s", got)
	}
}

func TestHourlyCommand(t *testing.T) {
	got := output(t, "hourly", "-metric", "MET-02", "-days", "1")
	if !strings.Contains(got, "共 24 桶，读了 17 行") {
		t.Errorf("the hour series does not carry its shape:\n%s", got)
	}
	for _, want := range []string{"2026-08-16 00", "2026-08-16 23"} {
		if !strings.Contains(got, want) {
			t.Errorf("the hour series is missing %q:\n%s", want, got)
		}
	}
}

func TestCutCommand(t *testing.T) {
	got := output(t, "cut", "-metric", "MET-02", "-dim", "channel")
	for _, want := range []string{
		"应用商店  9   9", "搜索    7   7", "社交    5   5",
		"指标 MET-02 按 channel 分组，共 3 组，读了 22 行，缺维度 1 行",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the cut does not carry %q:\n%s", want, got)
		}
	}

	var buf bytes.Buffer
	if err := run([]string{"cut", "-metric", "MET-02"}, &buf); err == nil {
		t.Error("a cut with no dimension was accepted")
	}
}

func TestFanCommand(t *testing.T) {
	got := output(t, "fan", "-metric", "MET-02")
	for _, want := range []string{
		"SH-1  一号分片", "SH-4  四号分片",
		"指标 MET-02，分片 4 个，有数据 3 个，合计 37 行、求和 117990",
		"每片都报到 true，空位 0 个，分布均衡 false",
		"行数排序 SH-1(22) > SH-2(9) > SH-3(6)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the fan out does not carry %q:\n%s", want, got)
		}
	}
}

func TestDescribeCommand(t *testing.T) {
	got := output(t, "describe", "-metric", "MET-05")
	for _, want := range []string{
		"行数 9，求和 10790，最小 -120，最大 3200",
		"均值 1199，中位数 890，P95 3200，极差 3320",
		"E-0027  3200",
		"E-0029  690",
		"E-0033  1120",
		"E-0038  890",
		"E-0041  -120",
		"末尾 5 个值按落库顺序",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the description does not carry %q:\n%s", want, got)
		}
	}
}

func TestHealthCommand(t *testing.T) {
	got := output(t, "health")
	for _, want := range []string{
		"SOURCE_STALE", "VALUE_MISSING", "DUPLICATE_ROW", "VALUE_OUT_OF_RANGE",
		"E-0013", "E-0039", "E-0041", "E-0042",
		"检查 36 行，干净 27 行，有问题 9 行，问题 4 类",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the health check does not carry %q:\n%s", want, got)
		}
	}
}

func TestQuietCommand(t *testing.T) {
	got := output(t, "quiet")
	for _, want := range []string{"SOURCE_STALE", "SRC-03", "安静过久 1 类"} {
		if !strings.Contains(got, want) {
			t.Errorf("the quiet sources do not carry %q:\n%s", want, got)
		}
	}
}

func TestNewAppLoadsTheDemonstrationWarehouse(t *testing.T) {
	var buf bytes.Buffer
	a, err := newApp(&buf)
	if err != nil {
		t.Fatalf("load the warehouse: %v", err)
	}
	if got := a.store.CountEvents(); got != 44 {
		t.Errorf("%d row(s), want 44", got)
	}
}
