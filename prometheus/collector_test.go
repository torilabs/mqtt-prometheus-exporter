package prometheus

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/torilabs/mqtt-prometheus-exporter/config"
)

func collectValues(t *testing.T, c Collector) map[string]float64 {
	t.Helper()
	ch := make(chan prometheus.Metric, 16)
	c.Collect(ch)
	close(ch)
	values := make(map[string]float64)
	for m := range ch {
		var pb dto.Metric
		if err := m.Write(&pb); err != nil {
			t.Fatalf("write metric: %v", err)
		}
		key := ""
		for _, lp := range pb.GetLabel() {
			key += lp.GetName() + "=" + lp.GetValue() + ";"
		}
		values[key] = pb.GetGauge().GetValue()
	}
	return values
}

// Two metrics may share a Prometheus name and MQTT topic while differing in
// constant labels (e.g. two json_field extractions published under one name).
// They are distinct series and must not overwrite each other in the cache.
func TestCollector_SameNameAndTopicDifferentConstLabels(t *testing.T) {
	in := config.Metric{
		PrometheusName: "temperature",
		MqttTopic:      "/home/sensor",
		MetricType:     "gauge",
		ConstantLabels: prometheus.Labels{"location": "in"},
	}
	out := in
	out.ConstantLabels = prometheus.Labels{"location": "out"}

	c := NewCollector(time.Minute, []config.Metric{in, out})
	c.Observe(in, "/home/sensor", 21.5, "/home/sensor")
	c.Observe(out, "/home/sensor", 5.0, "/home/sensor")

	values := collectValues(t, c)
	if len(values) != 2 {
		t.Fatalf("expected 2 series, got %d: %v", len(values), values)
	}
	if got := values["location=in;topic=/home/sensor;"]; got != 21.5 {
		t.Errorf("in series = %v, want 21.5 (all: %v)", got, values)
	}
	if got := values["location=out;topic=/home/sensor;"]; got != 5.0 {
		t.Errorf("out series = %v, want 5.0 (all: %v)", got, values)
	}
}

// The same series observed again must still replace the previous value
// rather than accumulate duplicate series.
func TestCollector_SameSeriesOverwrites(t *testing.T) {
	m := config.Metric{
		PrometheusName: "temperature",
		MqttTopic:      "/home/sensor",
		MetricType:     "gauge",
		ConstantLabels: prometheus.Labels{"location": "in"},
	}
	c := NewCollector(time.Minute, []config.Metric{m})
	c.Observe(m, "/home/sensor", 21.5, "/home/sensor")
	c.Observe(m, "/home/sensor", 22.0, "/home/sensor")

	values := collectValues(t, c)
	if len(values) != 1 {
		t.Fatalf("expected 1 series, got %d: %v", len(values), values)
	}
	if got := values["location=in;topic=/home/sensor;"]; got != 22.0 {
		t.Errorf("series = %v, want 22.0", got)
	}
}
