package prometheus

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	gocache "github.com/patrickmn/go-cache"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/torilabs/mqtt-prometheus-exporter/config"
	"github.com/torilabs/mqtt-prometheus-exporter/log"
	"go.uber.org/zap"
)

// Collector is an extended interface of prometheus.Collector.
type Collector interface {
	prometheus.Collector
	Observe(metric config.Metric, topic string, v float64, labelValues ...string)
}

type memoryCachedCollector struct {
	cache        *gocache.Cache
	descriptions []*prometheus.Desc
}

type collectorEntry struct {
	m  prometheus.Metric
	ts time.Time
}

// NewCollector constructs collector for incoming prometheus metrics.
func NewCollector(expiration time.Duration, possibleMetrics []config.Metric) Collector {
	if len(possibleMetrics) == 0 {
		log.Logger.Warn("No metrics are configured.")
	}
	descs := make([]*prometheus.Desc, 0, len(possibleMetrics))
	for _, m := range possibleMetrics {
		descs = append(descs, m.PrometheusDescription())
	}
	return &memoryCachedCollector{
		cache:        gocache.New(expiration, expiration*10),
		descriptions: descs,
	}
}

func (c *memoryCachedCollector) Observe(metric config.Metric, topic string, v float64, labelValues ...string) {
	m, err := prometheus.NewConstMetric(metric.PrometheusDescription(), metric.PrometheusValueType(), v, labelValues...)
	if err != nil {
		log.Logger.With(zap.Error(err)).Warnf("Creation of prometheus metric failed.")
		return
	}
	c.cache.SetDefault(cacheKey(metric, topic, labelValues), &collectorEntry{m: m, ts: time.Now()})
}

// cacheKey identifies one series. Name and topic alone are not enough:
// metrics sharing both can still be distinct series when their constant
// labels or topic label values differ, and those must not overwrite
// each other in the cache.
func cacheKey(metric config.Metric, topic string, labelValues []string) string {
	var b strings.Builder
	b.WriteString(strconv.Quote(metric.PrometheusName))
	b.WriteString(strconv.Quote(topic))
	b.WriteString("|const|")
	for _, k := range slices.Sorted(maps.Keys(metric.ConstantLabels)) {
		b.WriteString(strconv.Quote(k))
		b.WriteString(strconv.Quote(metric.ConstantLabels[k]))
	}
	b.WriteString("|labels|")
	for _, v := range labelValues {
		b.WriteString(strconv.Quote(v))
	}
	return b.String()
}

func (c *memoryCachedCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, desc := range c.descriptions {
		ch <- desc
	}
}

func (c *memoryCachedCollector) Collect(mc chan<- prometheus.Metric) {
	log.Logger.Debugf("Collecting. Returned '%d' metrics.", c.cache.ItemCount())
	for _, rawItem := range c.cache.Items() {
		item := rawItem.Object.(*collectorEntry)
		mc <- prometheus.NewMetricWithTimestamp(item.ts, item.m)
	}
}
