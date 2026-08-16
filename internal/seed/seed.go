// Package seed loads a demonstration warehouse: two days of one product's events.
package seed

import (
	"zhibiao/internal/model"
	"zhibiao/internal/store"
)

// Events is how many raw rows the demonstration warehouse already holds.
const Events = 44

// At is the instant the books are pinned to.
func At() (year int, month int, day int, hour int, minute int) {
	return 2026, 8, 16, 14, 0
}

// Load fills a store with the demonstration warehouse.
func Load() (*store.Store, error) {
	st := store.New(model.At(2026, 8, 16, 14, 0))

	if err := loadShards(st); err != nil {
		return nil, err
	}
	if err := loadSources(st); err != nil {
		return nil, err
	}
	if err := loadDimensions(st); err != nil {
		return nil, err
	}
	if err := loadTenants(st); err != nil {
		return nil, err
	}
	if err := loadMetrics(st); err != nil {
		return nil, err
	}
	if err := loadEvents(st); err != nil {
		return nil, err
	}
	st.SetNextEvent(Events)
	return st, nil
}

func loadShards(st *store.Store) error {
	for _, shard := range []model.Shard{
		{ID: "SH-1", Name: "一号分片", Slot: 1},
		{ID: "SH-2", Name: "二号分片", Slot: 2},
		{ID: "SH-3", Name: "三号分片", Slot: 3},
		{ID: "SH-4", Name: "四号分片", Slot: 4},
	} {
		if err := st.PutShard(shard); err != nil {
			return err
		}
	}
	return nil
}

func loadSources(st *store.Store) error {
	for _, source := range []model.Source{
		{
			ID: "SRC-01", Name: "App 埋点", State: model.SourceLive, ShardID: "SH-1",
			LastDropAt: model.At(2026, 8, 16, 13, 52), Rows: 20,
		},
		{
			ID: "SRC-02", Name: "Web 埋点", State: model.SourceLive, ShardID: "SH-2",
			LastDropAt: model.At(2026, 8, 16, 13, 40), Rows: 14,
		},
		{
			ID: "SRC-03", Name: "支付回执", State: model.SourceLive, ShardID: "SH-3",
			LastDropAt: model.At(2026, 8, 16, 6, 10), Rows: 8,
		},
		{
			ID: "SRC-04", Name: "客服工单", State: model.SourcePaused, ShardID: "SH-4",
			LastDropAt: model.At(2026, 8, 15, 18, 0), Rows: 2,
		},
	} {
		if err := st.PutSource(source); err != nil {
			return err
		}
	}
	return nil
}

func loadDimensions(st *store.Store) error {
	for _, dim := range []model.Dimension{
		{ID: "channel", Name: "渠道", Values: []string{"应用商店", "搜索", "社交", "短信"}},
		{ID: "region", Name: "地区", Values: []string{"华东", "华北", "华南", "西部"}},
		{ID: "device", Name: "设备", Values: []string{"安卓", "苹果", "桌面"}},
	} {
		if err := st.PutDimension(dim); err != nil {
			return err
		}
	}
	return nil
}

func loadTenants(st *store.Store) error {
	for _, tenant := range []model.Tenant{
		{ID: "T-001", Name: "主站", Plan: "旗舰", RawRows: true},
		{ID: "T-002", Name: "小程序", Plan: "标准", RawRows: false},
	} {
		if err := st.PutTenant(tenant); err != nil {
			return err
		}
	}
	return nil
}

func loadMetrics(st *store.Store) error {
	for _, metric := range []model.Metric{
		{
			ID: "MET-01", Name: "活跃用户数", Kind: model.KindUnique,
			SourceID: "SRC-01", Unit: "人", Event: "open",
		},
		{
			ID: "MET-02", Name: "事件数", Kind: model.KindCount,
			SourceID: "SRC-01", Unit: "次",
		},
		{
			ID: "MET-03", Name: "成交额", Kind: model.KindSum,
			SourceID: "SRC-03", Unit: "元", Event: "pay",
		},
		{
			ID: "MET-04", Name: "下单转化率", Kind: model.KindRatio,
			SourceID: "SRC-01", Unit: "%", Event: "order", OverEvent: "open",
		},
		{
			ID: "MET-05", Name: "首屏时长 P95", Kind: model.KindQuantile,
			SourceID: "SRC-02", Unit: "毫秒", Place: 9500, Event: "paint",
		},
		{
			ID: "MET-06", Name: "平均首屏时长", Kind: model.KindMean,
			SourceID: "SRC-02", Unit: "毫秒", Event: "paint",
		},
		// MET-07 was written down with a quantile place nobody filled in, so the
		// warehouse cannot work it out at all.
		{
			ID: "MET-07", Name: "待定分位数", Kind: model.KindQuantile,
			SourceID: "SRC-02", Unit: "毫秒",
		},
	} {
		if err := st.PutMetric(metric); err != nil {
			return err
		}
	}
	return nil
}

type row struct {
	id       string
	source   string
	tenant   string
	name     string
	actor    string
	hour     int
	minute   int
	day      int
	value    int
	channel  string
	region   string
	device   string
	noActor  bool
	noDims   bool
	negative bool
}

func loadEvents(st *store.Store) error {
	for _, r := range rows() {
		event := model.Event{
			ID:       r.id,
			SourceID: r.source,
			TenantID: r.tenant,
			Name:     r.name,
			ActorID:  r.actor,
			At:       model.At(2026, 8, r.day, r.hour, r.minute),
			Value:    r.value,
		}
		if !r.noDims {
			event.Dims = map[string]string{}
			if r.channel != "" {
				event.Dims["channel"] = r.channel
			}
			if r.region != "" {
				event.Dims["region"] = r.region
			}
			if r.device != "" {
				event.Dims["device"] = r.device
			}
		}
		if r.noActor {
			event.ActorID = ""
		}
		if err := st.PutEvent(event); err != nil {
			return err
		}
	}
	return nil
}

// rows is the demonstration warehouse's raw rows, in the order they were dropped.
//
// Sixteen of them land between midnight and eight in the morning of the sixteenth,
// which is the part of a day a warehouse eight hours ahead of UTC has to be careful
// with, and five of the last day's rows have something wrong with them.
func rows() []row {
	return []row{
		// The fifteenth.
		{id: "E-0001", source: "SRC-01", tenant: "T-001", name: "open", actor: "a1", day: 15, hour: 10, minute: 5, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0002", source: "SRC-01", tenant: "T-001", name: "open", actor: "a2", day: 15, hour: 11, minute: 20, channel: "搜索", region: "华北", device: "苹果"},
		{id: "E-0003", source: "SRC-01", tenant: "T-001", name: "order", actor: "a1", day: 15, hour: 11, minute: 35, value: 12800, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0004", source: "SRC-01", tenant: "T-001", name: "open", actor: "a3", day: 15, hour: 14, minute: 10, channel: "社交", region: "华南", device: "安卓"},
		{id: "E-0005", source: "SRC-01", tenant: "T-001", name: "open", actor: "a1", day: 15, hour: 19, minute: 40, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0006", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a1", day: 15, hour: 19, minute: 45, value: 820, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0007", source: "SRC-03", tenant: "T-001", name: "pay", actor: "a1", day: 15, hour: 20, minute: 2, value: 12800, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0008", source: "SRC-04", tenant: "T-002", name: "ticket", actor: "b9", day: 15, hour: 18, minute: 0, channel: "短信", region: "西部", device: "桌面"},

		// The sixteenth, before eight in the morning.
		{id: "E-0009", source: "SRC-01", tenant: "T-001", name: "open", actor: "a4", day: 16, hour: 1, minute: 15, channel: "搜索", region: "华北", device: "苹果"},
		{id: "E-0010", source: "SRC-01", tenant: "T-001", name: "open", actor: "a5", day: 16, hour: 2, minute: 40, channel: "社交", region: "华南", device: "安卓"},
		{id: "E-0011", source: "SRC-01", tenant: "T-001", name: "order", actor: "a4", day: 16, hour: 3, minute: 5, value: 9900, channel: "搜索", region: "华北", device: "苹果"},
		{id: "E-0012", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a4", day: 16, hour: 3, minute: 10, value: 1450, channel: "搜索", region: "华北", device: "苹果"},
		{id: "E-0013", source: "SRC-03", tenant: "T-001", name: "pay", actor: "a4", day: 16, hour: 3, minute: 20, value: 9900, channel: "搜索", region: "华北", device: "苹果"},
		{id: "E-0014", source: "SRC-01", tenant: "T-002", name: "open", actor: "b1", day: 16, hour: 5, minute: 30, channel: "短信", region: "西部", device: "桌面"},
		{id: "E-0015", source: "SRC-02", tenant: "T-002", name: "paint", actor: "b1", day: 16, hour: 5, minute: 35, value: 2100, channel: "短信", region: "西部", device: "桌面"},
		{id: "E-0016", source: "SRC-01", tenant: "T-001", name: "open", actor: "a6", day: 16, hour: 7, minute: 55, channel: "应用商店", region: "华东", device: "安卓"},

		// The sixteenth, from eight in the morning.
		{id: "E-0017", source: "SRC-01", tenant: "T-001", name: "open", actor: "a1", day: 16, hour: 8, minute: 10, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0018", source: "SRC-01", tenant: "T-001", name: "open", actor: "a2", day: 16, hour: 9, minute: 5, channel: "搜索", region: "华北", device: "苹果"},
		{id: "E-0019", source: "SRC-01", tenant: "T-001", name: "order", actor: "a1", day: 16, hour: 9, minute: 20, value: 15600, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0020", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a1", day: 16, hour: 9, minute: 22, value: 760, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0021", source: "SRC-03", tenant: "T-001", name: "pay", actor: "a1", day: 16, hour: 9, minute: 30, value: 15600, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0022", source: "SRC-01", tenant: "T-001", name: "open", actor: "a3", day: 16, hour: 10, minute: 15, channel: "社交", region: "华南", device: "安卓"},
		{id: "E-0023", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a3", day: 16, hour: 10, minute: 18, value: 1980, channel: "社交", region: "华南", device: "安卓"},
		{id: "E-0024", source: "SRC-01", tenant: "T-001", name: "order", actor: "a3", day: 16, hour: 10, minute: 40, value: 4300, channel: "社交", region: "华南", device: "安卓"},
		{id: "E-0025", source: "SRC-03", tenant: "T-001", name: "pay", actor: "a3", day: 16, hour: 10, minute: 50, value: 4300, channel: "社交", region: "华南", device: "安卓"},
		{id: "E-0026", source: "SRC-01", tenant: "T-001", name: "open", actor: "a7", day: 16, hour: 11, minute: 5, channel: "搜索", region: "西部", device: "桌面"},
		{id: "E-0027", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a7", day: 16, hour: 11, minute: 7, value: 3200, channel: "搜索", region: "西部", device: "桌面"},
		{id: "E-0028", source: "SRC-01", tenant: "T-001", name: "open", actor: "a1", day: 16, hour: 12, minute: 0, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0029", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a1", day: 16, hour: 12, minute: 2, value: 690, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0030", source: "SRC-01", tenant: "T-001", name: "order", actor: "a7", day: 16, hour: 12, minute: 30, value: 7700, channel: "搜索", region: "西部", device: "桌面"},
		{id: "E-0031", source: "SRC-03", tenant: "T-001", name: "pay", actor: "a7", day: 16, hour: 12, minute: 35, value: 7700, channel: "搜索", region: "西部", device: "桌面"},
		{id: "E-0032", source: "SRC-01", tenant: "T-001", name: "open", actor: "a8", day: 16, hour: 13, minute: 10, channel: "社交", region: "华北", device: "苹果"},
		{id: "E-0033", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a8", day: 16, hour: 13, minute: 12, value: 1120, channel: "社交", region: "华北", device: "苹果"},
		{id: "E-0034", source: "SRC-01", tenant: "T-002", name: "open", actor: "b2", day: 16, hour: 13, minute: 20, channel: "短信", region: "西部", device: "桌面"},
		{id: "E-0035", source: "SRC-02", tenant: "T-002", name: "paint", actor: "b2", day: 16, hour: 13, minute: 25, value: 2450, channel: "短信", region: "西部", device: "桌面"},
		{id: "E-0036", source: "SRC-01", tenant: "T-002", name: "order", actor: "b2", day: 16, hour: 13, minute: 40, value: 3300, channel: "短信", region: "西部", device: "桌面"},
		{id: "E-0037", source: "SRC-01", tenant: "T-001", name: "open", actor: "a2", day: 16, hour: 13, minute: 50, channel: "搜索", region: "华北", device: "苹果"},
		{id: "E-0038", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a2", day: 16, hour: 13, minute: 52, value: 890, channel: "搜索", region: "华北", device: "苹果"},

		// The rows with something wrong with them.
		{id: "E-0039", source: "SRC-01", tenant: "T-001", name: "open", day: 16, hour: 9, minute: 45, channel: "应用商店", region: "华东", device: "安卓", noActor: true},
		{id: "E-0040", source: "SRC-01", tenant: "T-001", name: "open", actor: "a10", day: 16, hour: 10, minute: 0, noDims: true},
		{id: "E-0041", source: "SRC-02", tenant: "T-001", name: "paint", actor: "a10", day: 16, hour: 10, minute: 5, value: -120, channel: "搜索", region: "华北", device: "苹果"},
		{id: "E-0042", source: "SRC-01", tenant: "T-001", name: "open", actor: "a1", day: 16, hour: 8, minute: 10, channel: "应用商店", region: "华东", device: "安卓"},
		{id: "E-0043", source: "SRC-03", tenant: "T-001", name: "pay", actor: "a8", day: 16, hour: 5, minute: 50, value: 6600, channel: "社交", region: "华北", device: "苹果"},
		{id: "E-0044", source: "SRC-04", tenant: "T-002", name: "ticket", actor: "b3", day: 16, hour: 13, minute: 55, channel: "短信", region: "西部", device: "桌面"},
	}
}
