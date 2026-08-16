// Command zhibiao prints the analytics warehouse and can put it behind HTTP.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"text/tabwriter"

	"zhibiao/internal/api"
	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/quality"
	"zhibiao/internal/query"
	"zhibiao/internal/report"
	"zhibiao/internal/scope"
	"zhibiao/internal/seed"
	"zhibiao/internal/shard"
	"zhibiao/internal/store"
	"zhibiao/internal/window"
)

// Version is what the warehouse calls itself.
const Version = "zhibiao 1.0.0"

// DefaultAddr is where serve listens unless told otherwise.
const DefaultAddr = "127.0.0.1:8830"

// Actor is who the command line books its work against.
const Actor = "console"

// DefaultTenant is whose rows the command line reads unless told otherwise.
const DefaultTenant = "T-001"

// DefaultDays is how many days back the command line looks unless told otherwise.
const DefaultDays = 2

type app struct {
	store   *store.Store
	query   *query.Service
	shard   *shard.Service
	quality *quality.Service
	report  *report.Service
	out     io.Writer
}

func newApp(out io.Writer) (*app, error) {
	st, err := seed.Load()
	if err != nil {
		return nil, err
	}
	queries := query.New(st)
	shards := shard.New(st)
	checks := quality.New(st)
	return &app{
		store:   st,
		query:   queries,
		shard:   shards,
		quality: checks,
		report:  report.New(st, queries, shards, checks),
		out:     out,
	}, nil
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "zhibiao: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		usage(out)
		return nil
	}

	switch args[0] {
	case "version":
		fmt.Fprintln(out, Version)
		return nil
	case "help", "-h", "--help":
		usage(out)
		return nil
	}

	a, err := newApp(out)
	if err != nil {
		return err
	}

	switch args[0] {
	case "overview":
		return a.overview()
	case "sources":
		return a.sources()
	case "metrics":
		return a.metrics()
	case "dims":
		return a.dims()
	case "tenants":
		return a.tenants()
	case "buckets":
		return a.buckets(args[1:])
	case "rows":
		return a.rows(args[1:])
	case "work":
		return a.work(args[1:])
	case "board":
		return a.board(args[1:])
	case "daily":
		return a.daily(args[1:])
	case "hourly":
		return a.hourly(args[1:])
	case "cut":
		return a.cut(args[1:])
	case "fan":
		return a.fan(args[1:])
	case "describe":
		return a.describe(args[1:])
	case "health":
		return a.health()
	case "quiet":
		return a.quiet()
	case "serve":
		return a.serve(args[1:])
	default:
		return errs.New(errs.CodeBadRequest, "%q is not a subcommand; try help", args[0])
	}
}

func usage(out io.Writer) {
	fmt.Fprintln(out, Version)
	fmt.Fprintln(out, "用法: zhibiao <子命令> [参数]")
	for _, line := range []string{
		"  overview               一屏看完整个数仓",
		"  sources                数据源接入情况",
		"  metrics                指标定义",
		"  dims                   维度",
		"  tenants                租户",
		"  buckets [-grain G]     口径窗口切出来的桶",
		"  rows [-tenant T]       原始明细（需要租户有权限）",
		"  work -metric M         算一个指标",
		"  board [-tenant T]      看板：把所有指标算一遍",
		"  daily -metric M        按天的序列",
		"  hourly -metric M       按小时的序列",
		"  cut -metric M -dim D   按维度分组",
		"  fan -metric M          分片扫描",
		"  describe -metric M     一个指标的全部统计量",
		"  health                 当天的数据质量",
		"  quiet                  已经安静太久的数据源",
		"  serve [-addr A]        启动 HTTP 服务",
		"  version / help         版本与帮助",
	} {
		fmt.Fprintln(out, line)
	}
}

func (a *app) table() *tabwriter.Writer {
	return tabwriter.NewWriter(a.out, 0, 0, 2, ' ', 0)
}

// scopeFlags reads the terms a query runs under off the command line.
func (a *app) scopeFlags(name string, args []string) (context.Context, scope.Scope, *flag.FlagSet, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenant := fs.String("tenant", DefaultTenant, "租户")
	days := fs.Int("days", DefaultDays, "往前看几天")
	metric := fs.String("metric", "", "指标编号")
	dim := fs.String("dim", "", "维度编号")
	grain := fs.String("grain", string(window.GrainDay), "粒度")
	if err := fs.Parse(args); err != nil {
		return nil, scope.Scope{}, nil, errs.Wrap(errs.CodeBadRequest, err, "%s", name)
	}
	_ = metric
	_ = dim
	_ = grain

	if *days <= 0 {
		return nil, scope.Scope{}, nil, errs.New(errs.CodeBadRequest, "%s: 往前看 %d 天", name, *days)
	}
	now := a.store.Now()
	to := window.StartOfDay(now).AddDate(0, 0, 1)
	from := window.StartOfDay(now).AddDate(0, 0, -(*days - 1))

	raw := false
	if tenantRow, err := a.store.Tenant(*tenant); err == nil {
		raw = tenantRow.RawRows
	}
	held, err := scope.Of(*tenant, window.Span{From: from, To: to}, Actor, raw)
	if err != nil {
		return nil, scope.Scope{}, nil, err
	}
	return scope.With(context.Background(), held), held, fs, nil
}

func (a *app) overview() error {
	out, err := a.report.Overview()
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "台账时刻 %s\n", out.At)
	fmt.Fprintf(a.out, "数据源 %d 个，接入中 %d 个，已安静 %d 个，分片 %d 个\n",
		out.Sources, out.SourcesFeeding, out.SourcesStale, out.Shards)
	fmt.Fprintf(a.out, "维度 %d 个，指标 %d 个，可计算 %d 个，租户 %d 家\n",
		out.Dimensions, out.Metrics, out.MetricsWorkable, out.Tenants)
	fmt.Fprintf(a.out, "明细 %d 行，覆盖 %d 天，从 %s 到 %s\n",
		out.Rows, out.Days, out.FirstRowAt, out.LastRowAt)
	fmt.Fprintf(a.out, "当天 %d 行，其中有问题 %d 行，问题 %d 类\n",
		out.TodayRows, out.Faults, out.FaultKinds)
	return nil
}

func (a *app) sources() error {
	w := a.table()
	fmt.Fprintln(w, "编号\t名称\t状态\t分片\t最后落库\t安静小时\t安静过久\t明细\t指标")
	for _, row := range a.report.Sources() {
		stale := "否"
		if row.Stale {
			stale = "是"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\t%s\t%d\t%d\n",
			row.SourceID, row.Name, row.StateLabel, row.ShardID,
			row.LastDropAt, row.QuietHours, stale, row.Rows, row.Metrics)
	}
	return w.Flush()
}

func (a *app) metrics() error {
	w := a.table()
	fmt.Fprintln(w, "编号\t名称\t口径\t数据源\t单位\t事件\t分位\t分母\t可计算")
	for _, row := range a.report.Metrics() {
		workable := "否"
		if row.Workable {
			workable = "是"
		}
		event := row.Event
		if event == "" {
			event = "-"
		}
		over := row.OverEvent
		if over == "" {
			over = "-"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n",
			row.MetricID, row.Name, row.KindLabel, row.SourceID, row.Unit,
			event, row.Place, over, workable)
	}
	return w.Flush()
}

func (a *app) dims() error {
	w := a.table()
	fmt.Fprintln(w, "编号\t名称\t取值\t有值行\t缺值行")
	for _, row := range a.report.Dimensions() {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\n",
			row.DimID, row.Name, strings.Join(row.Values, "/"), row.Rows, row.Missing)
	}
	return w.Flush()
}

func (a *app) tenants() error {
	w := a.table()
	fmt.Fprintln(w, "编号\t名称\t套餐\t可看明细\t明细行\t去重人数")
	for _, row := range a.report.Tenants() {
		raw := "否"
		if row.RawRows {
			raw = "是"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%d\n",
			row.TenantID, row.Name, row.Plan, raw, row.Rows, row.Actors)
	}
	return w.Flush()
}

func (a *app) buckets(args []string) error {
	fs := flag.NewFlagSet("buckets", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	grain := fs.String("grain", string(window.GrainDay), "粒度")
	days := fs.Int("days", DefaultDays, "往前看几天")
	if err := fs.Parse(args); err != nil {
		return errs.Wrap(errs.CodeBadRequest, err, "buckets")
	}
	if *days <= 0 {
		return errs.New(errs.CodeBadRequest, "buckets: 往前看 %d 天", *days)
	}

	now := a.store.Now()
	to := window.StartOfDay(now).AddDate(0, 0, 1)
	from := window.StartOfDay(now).AddDate(0, 0, -(*days - 1))
	span := window.Span{From: from, To: to}

	buckets, err := window.Series(span, window.Grain(*grain))
	if err != nil {
		return err
	}

	w := a.table()
	fmt.Fprintln(w, "序\t标签\t开始\t结束")
	for i, bucket := range buckets {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\n",
			i+1, bucket.Label, model.Stamp(bucket.Start), model.Stamp(bucket.End()))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "口径 %s，%s ~ %s，共 %d 桶，跨 %d 天\n",
		window.GrainLabel(window.Grain(*grain)),
		model.Stamp(span.From), model.Stamp(span.To), len(buckets), span.Days())
	return nil
}

func (a *app) rows(args []string) error {
	ctx, held, _, err := a.scopeFlags("rows", args)
	if err != nil {
		return err
	}
	events, err := a.query.Rows(ctx)
	if err != nil {
		return err
	}

	w := a.table()
	fmt.Fprintln(w, "编号\t数据源\t事件\t行为人\t时刻\t数值\t渠道\t地区\t设备")
	for _, event := range events {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\n",
			event.ID, event.SourceID, event.Name, dash(event.ActorID),
			model.Stamp(event.At), event.Value,
			dash(event.Dim("channel")), dash(event.Dim("region")), dash(event.Dim("device")))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "口径 %s，共 %d 行\n", held.Label(), len(events))
	return nil
}

func dash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

func (a *app) work(args []string) error {
	ctx, held, fs, err := a.scopeFlags("work", args)
	if err != nil {
		return err
	}
	metricID := fs.Lookup("metric").Value.String()
	if metricID == "" {
		return errs.New(errs.CodeBadRequest, "work: 用 -metric 指定指标")
	}

	figure, err := a.query.Work(ctx, metricID)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "%s %s（%s）在 %s 上：%d %s，读了 %d 行\n",
		figure.MetricID, figure.Name, figure.Kind, held.Label(),
		figure.Value, figure.Unit, figure.Rows)
	return nil
}

func (a *app) board(args []string) error {
	ctx, _, _, err := a.scopeFlags("board", args)
	if err != nil {
		return err
	}
	out, err := a.report.Dashboard(ctx)
	if err != nil {
		return err
	}

	w := a.table()
	fmt.Fprintln(w, "指标\t名称\t口径\t数值\t单位\t行数")
	for _, figure := range out.Figures {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%d\n",
			figure.MetricID, figure.Name, figure.Kind, figure.Value, figure.Unit, figure.Rows)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "口径 %s，算出 %d 个指标\n", out.Scope, len(out.Figures))
	for _, finding := range out.Refused {
		fmt.Fprintf(a.out, "未算出 %s %d 个：%s\n", finding.Code, finding.Rows, finding.Detail)
	}
	fmt.Fprintf(a.out, "未算出 %d 类\n", quality.Kinds(out.Refused))
	return nil
}

func (a *app) printSeries(out query.SeriesOut) error {
	w := a.table()
	fmt.Fprintln(w, "桶\t行数\t数值")
	for _, point := range out.Points {
		fmt.Fprintf(w, "%s\t%d\t%d\n", point.Label, point.Rows, point.Value)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "指标 %s，口径 %s，共 %d 桶，读了 %d 行，落在桶外 %d 行\n",
		out.MetricID, out.Grain, len(out.Points), out.Rows, len(out.Outside))
	if len(out.Outside) > 0 {
		fmt.Fprintf(a.out, "桶外行 %s\n", strings.Join(out.Outside, ","))
	}
	return nil
}

func (a *app) daily(args []string) error {
	ctx, _, fs, err := a.scopeFlags("daily", args)
	if err != nil {
		return err
	}
	metricID := fs.Lookup("metric").Value.String()
	if metricID == "" {
		return errs.New(errs.CodeBadRequest, "daily: 用 -metric 指定指标")
	}
	out, err := a.report.Daily(ctx, metricID)
	if err != nil {
		return err
	}
	return a.printSeries(out)
}

func (a *app) hourly(args []string) error {
	ctx, _, fs, err := a.scopeFlags("hourly", args)
	if err != nil {
		return err
	}
	metricID := fs.Lookup("metric").Value.String()
	if metricID == "" {
		return errs.New(errs.CodeBadRequest, "hourly: 用 -metric 指定指标")
	}
	out, err := a.report.Hourly(ctx, metricID)
	if err != nil {
		return err
	}
	return a.printSeries(out)
}

func (a *app) cut(args []string) error {
	ctx, _, fs, err := a.scopeFlags("cut", args)
	if err != nil {
		return err
	}
	metricID := fs.Lookup("metric").Value.String()
	dimID := fs.Lookup("dim").Value.String()
	if metricID == "" || dimID == "" {
		return errs.New(errs.CodeBadRequest, "cut: 用 -metric 与 -dim 指定指标和维度")
	}

	out, err := a.report.Cut(ctx, metricID, dimID)
	if err != nil {
		return err
	}

	w := a.table()
	fmt.Fprintln(w, "取值\t行数\t数值")
	for _, group := range out.Groups {
		fmt.Fprintf(w, "%s\t%d\t%d\n", group.Key, group.Rows, group.Value)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "指标 %s 按 %s 分组，共 %d 组，读了 %d 行，缺维度 %d 行\n",
		out.MetricID, out.DimID, len(out.Groups), out.Rows, out.Missing)
	return nil
}

func (a *app) fan(args []string) error {
	ctx, _, fs, err := a.scopeFlags("fan", args)
	if err != nil {
		return err
	}
	metricID := fs.Lookup("metric").Value.String()
	if metricID == "" {
		return errs.New(errs.CodeBadRequest, "fan: 用 -metric 指定指标")
	}

	scan, err := a.shard.Run(ctx, metricID)
	if err != nil {
		return err
	}

	w := a.table()
	fmt.Fprintln(w, "分片\t名称\t数据源\t行数\t去重人数\t求和\t最大值")
	for _, one := range scan.Slices {
		fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%d\t%d\t%d\n",
			dash(one.ShardID), dash(one.Name), one.Sources, one.Rows, one.Actors, one.Sum, one.Max)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "指标 %s，分片 %d 个，有数据 %d 个，合计 %d 行、求和 %d\n",
		scan.MetricID, scan.Shards, scan.Loaded, scan.Rows, scan.Sum)
	fmt.Fprintf(a.out, "每片都报到 %v，空位 %d 个，分布均衡 %v\n",
		scan.Named(), scan.Blanks(), scan.Balanced())
	busiest := scan.Busiest()
	names := make([]string, 0, len(busiest))
	for _, one := range busiest {
		names = append(names, fmt.Sprintf("%s(%d)", one.ShardID, one.Rows))
	}
	fmt.Fprintf(a.out, "行数排序 %s\n", strings.Join(names, " > "))
	return nil
}

func (a *app) describe(args []string) error {
	ctx, _, fs, err := a.scopeFlags("describe", args)
	if err != nil {
		return err
	}
	metricID := fs.Lookup("metric").Value.String()
	if metricID == "" {
		return errs.New(errs.CodeBadRequest, "describe: 用 -metric 指定指标")
	}

	out, err := a.query.Describe(ctx, metricID)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.out, "行数 %d，求和 %d，最小 %d，最大 %d\n", out.Count, out.Sum, out.Min, out.Max)
	fmt.Fprintf(a.out, "均值 %d，中位数 %d，P95 %d，极差 %d\n", out.Mean, out.Median, out.P95, out.Spread)

	w := a.table()
	fmt.Fprintln(w, "行\t数值")
	for i, value := range out.Tail {
		row := "-"
		if i < len(out.TailRows) {
			row = out.TailRows[i]
		}
		fmt.Fprintf(w, "%s\t%d\n", row, value)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "末尾 %d 个值按落库顺序\n", len(out.Tail))
	return nil
}

func (a *app) health() error {
	out, err := a.report.Health(a.store.Now())
	if err != nil {
		return err
	}

	w := a.table()
	fmt.Fprintln(w, "问题\t行数\t首行\t属于数据\t说明")
	for _, finding := range out.Findings {
		about := "否"
		if finding.AboutTheData {
			about = "是"
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\n",
			finding.Code, finding.Rows, dash(finding.FirstRow), about, finding.Detail)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "检查 %d 行，干净 %d 行，有问题 %d 行，问题 %d 类\n",
		out.Rows, out.Clean, out.Faults, out.Kinds)
	return nil
}

func (a *app) quiet() error {
	findings := a.report.Quiet()
	w := a.table()
	fmt.Fprintln(w, "问题\t数据源数\t说明")
	for _, finding := range findings {
		fmt.Fprintf(w, "%s\t%d\t%s\n", finding.Code, finding.Rows, finding.Detail)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.out, "安静过久 %d 类\n", quality.Kinds(findings))
	return nil
}

func (a *app) serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	addr := fs.String("addr", DefaultAddr, "监听地址")
	if err := fs.Parse(args); err != nil {
		return errs.Wrap(errs.CodeBadRequest, err, "serve")
	}

	logger := log.New(a.out, "zhibiao ", log.LstdFlags)
	fmt.Fprintf(a.out, "监听 %s\n", *addr)
	return api.Listen(*addr, api.Deps{
		Store:   a.store,
		Query:   a.query,
		Shard:   a.shard,
		Quality: a.quality,
		Report:  a.report,
		Logger:  logger,
	})
}
