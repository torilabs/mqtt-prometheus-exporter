# MQTT Prometheus Exporter

_The MQTT Prometheus exporter subscribes to an MQTT broker and publishes the received messages as Prometheus metrics._

## Contents

- [How it works](#how-it-works)
- [Configuration](#configuration)
- [Build & Run](#build--run)
- [Docker image](#docker-image)
- [Prometheus scrape configuration](#prometheus-scrape-configuration)
- [Endpoints](#endpoints)
- [Troubleshooting](#troubleshooting)
- [Development](#development)

## How it works

1. On start the exporter connects to the MQTT broker and subscribes to every topic listed in `metrics` (subscription QoS 0).
2. Each received message is parsed into a number (raw or from JSON) and stored in an in-memory cache, together with the exact time the message was read.
3. When Prometheus scrapes `/metrics`, all cached values are returned (together with application metrics) with their original timestamps. This helps Prometheus and tools like Grafana to interpret the values correctly on the time axis.
4. A cached value is replaced when a new message arrives on the same topic for the same metric, and removed when it is not refreshed within `cache.expiration`.

The exporter is configured with a single yaml file; Prometheus then scrapes the `/metrics` endpoint, e.g. `http://localhost:8079/metrics`.

Each metric series is identified by the metric name and the **concrete** topic the message was received on. A wildcard subscription such as `/home/+/temperature` therefore produces one series per matching topic (see the example below).

**Raw or JSON message**

MQTT Prometheus exporter consumes messages containing raw numeric value e.g. `12.5` or the value encoded in JSON e.g. `{"temperature":12.5}`.
To enable JSON message format and consume values use `json_field` in metrics configuration.

Messages that cannot be processed (non-numeric payload, invalid JSON, `json_field` not present) are skipped and a warning is logged. The previously cached value is kept until it expires.

`json_field` is a dot-separated path into the JSON object (e.g. `total.count`). Values are read from objects only; array indexes are not supported, and the root of the message must be a JSON object.

**Multiple metrics from single JSON message**

You can configure multiple metrics to be extracted from the same MQTT topic. This is particularly useful when working with JSON messages that contain multiple values. Each metric definition can specify a different `json_field` to extract different values from the same message.

For example, given a JSON message on topic `/home/overview`:
```json
{
  "total": {
    "count": 22
  },
  "enabled": 1
}
```

You can define multiple metrics for the same topic:
```yaml
metrics:
  - mqtt_topic: "/home/overview"
    prom_name: "sensor_count"
    type: "gauge"
    json_field: "total.count"
  - mqtt_topic: "/home/overview"
    prom_name: "sensor_enabled"
    type: "gauge"
    json_field: "enabled"
```

The exporter will subscribe once to `/home/overview` and extract both metrics from each received message, making it efficient for complex JSON payloads.

**Example of metric**

Output on `/metrics` for the `temperature` metric defined in the [config file](#config-file) below (the trailing number is the timestamp in milliseconds):
```
# HELP temperature temperature measured on home sensors
# TYPE temperature gauge
temperature{mylabel="label value",topic="/home/kitchen/temperature"} 21.568 1601809393358
temperature{mylabel="label value",topic="/home/bedroom/temperature"} 20.155 1601809389335
```

## Configuration

MQTT Prometheus exporter requires yaml configuration file to be provided. The file is read once at start; restart the exporter to apply changes. An invalid configuration (e.g. a missing `prom_name`/`mqtt_topic`) stops the exporter on start with an error.

### Config file

Every option except `metrics` is optional. If the default value matches your choice you can omit it.

```yaml
# Logger configuration
logging:
  # logging level - default: INFO
  # (DEBUG logs every received message and every scrape)
  level: DEBUG
  # development mode of logging - default: false
  developmentMode: false

# HTTP server configuration
server:
  # server port - default: 8079
  port: 8080

# MQTT client configuration
mqtt:
  # MQTT broker to connect to. No default is applied by the exporter,
  # so set it explicitly (e.g. "tcp://127.0.0.1").
  # The format should be "scheme://host", where "scheme"
  # is one of "tcp", "ssl", or "ws" and "host" is the ip-address (or hostname).
  # The port is configured separately, see below.
  # IPv6 is supported. Use host in format of "[fd12:3456:789a::1]".
  host: "ws://10.0.0.15"
  # MQTT broker port - default: 9641
  # (the standard MQTT ports are 1883 for tcp and 8883 for ssl)
  port: 9001
  # username for connection to MQTT broker
  username: ""
  # password for connection to MQTT broker
  password: ""
  # connection, ping and subscription timeout - default: 3s
  timeout: 3s

# internal cache holding collected metrics configuration
cache:
  # expiration duration of collected entries - default: 60s
  # Set it higher than the interval at which your devices publish,
  # otherwise values disappear between messages.
  # expiration <= 0 means no expiration
  expiration: 60s

# list of metrics to be exported
metrics:
    # name of the MQTT topic
  - mqtt_topic: "/home/+/temperature"
    # MQTT wildcards "+" (single level) and "#" (multi level) are supported
    # name of the exported metric in prometheus
    # (must match [a-zA-Z_:][a-zA-Z0-9_:]*)
    prom_name: "temperature"
    # type of prometheus metric, valid values are: "gauge" and "counter"
    # any other/omitted value exports the metric as "untyped"
    type: "gauge"
    # prometheus help text of the metric
    help: "temperature measured on home sensors"
    # list of constant labels with values added to metric
    const_labels:
      - mylabel: "label value"
    # list of labels with topic name index
    # index represents part number of topic name split by "/"
    # (indexes start at 1, the leading "/" yields an empty part 0;
    #  negative values count from the end of the topic)
    # example below add {device: "sensorX", negative_idx: "sensorX", out_of_range: ""} labels
    #   when message received from topic "/home/sensorX/temperature"
    topic_labels:
      - device: 2
      - negative_idx: -2
      - out_of_range: 5
  - mqtt_topic: "/home/rpi/memory"
    prom_name: "rpi_memory"
    type: "gauge"
    help: "free memory of the Raspberry Pi"
  - mqtt_topic: "/home/overview"
    prom_name: "sensor_count"
    type: "gauge"
    # using json_field you can consume message in a valid JSON format
    # value is then parsed from JSON tree by the given path/field
    json_field: "total.count"
```

Minimal config file can contain only `mqtt.host` and `metrics` definition. Default values will be used for logging level (`INFO`), HTTP server port (`8079`), MQTT port (`9641`), MQTT timeout (`3s`) and cache expiration (`60s`):

```yaml
mqtt:
  host: "tcp://127.0.0.1"
  port: 1883
metrics:
  - mqtt_topic: "/home/+/temperature"
    prom_name: "temperature"
    type: "gauge"
```

**Notes**

- Several metrics can share the same `mqtt_topic`; the exporter subscribes to the topic once.
- Every metric carries a `topic` label with the full topic of the received message, in addition to `const_labels` and `topic_labels`.
- A `topic_labels` index outside the topic range results in an empty label value.
- Label names and `prom_name` must be valid Prometheus names; two metrics with the same `prom_name` must use the same label names.
- The MQTT password is stored in plain text in the config file; restrict its file permissions or mount it as a secret.


## Build & Run
To build the binary run:
```bash
make build
```

Run the binary with optional `config` parameter provided:
```bash
./mqtt-prometheus-exporter [--config=<path to yaml config file>]
```
If you don't provide `config` parameter, application will search on default path: `./config.yaml`.

Other useful make targets: `make test` (unit tests with race detector), `make check` (linter) and `make all` (clean, check, test, build). The exporter stops gracefully on `SIGINT`/`SIGTERM`.

## Docker image
Public docker image is available for multiple platforms: https://hub.docker.com/r/torilabs/mqtt-prometheus-exporter
```
docker run -it -p 8079:8079 -v $(pwd)/my-config.yaml:/config.yaml --rm torilabs/mqtt-prometheus-exporter:latest
```
Images are tagged with `latest` and with the release version (e.g. `v1.2.3`); pin a version in production. Supported platforms: `linux/amd64`, `linux/arm64` and `linux/arm/v7` (e.g. Raspberry Pi).

If you change `server.port`, publish that port instead. When the broker runs on the Docker host, `mqtt.host` must be reachable from inside the container (`localhost` points to the container itself).

Example `docker-compose.yml`:
```yaml
services:
  mqtt-exporter:
    image: torilabs/mqtt-prometheus-exporter:latest
    restart: unless-stopped
    ports:
      - "8079:8079"
    volumes:
      - ./config.yaml:/config.yaml:ro
```

## Prometheus scrape configuration

```yaml
scrape_configs:
  - job_name: mqtt
    static_configs:
      - targets: ["localhost:8079"]
```

Because the exporter attaches the original message time to each sample, `honor_timestamps` (default `true`) should stay enabled.

## Endpoints

| Path           | Description |
|----------------|-------------|
| `/metrics`     | Collected MQTT metrics plus Go/process application metrics in Prometheus format. |
| `/healthcheck` | JSON health status; reports failure while the MQTT client is disconnected. |

## Troubleshooting

- **Exporter exits on start with `MQTT connection timed out` / `failed`** – check `mqtt.host` (including scheme), `mqtt.port`, credentials and that the broker is reachable; consider raising `mqtt.timeout`.
- **Metric is missing on `/metrics`** – set `logging.level: DEBUG` and check that messages arrive. Look for warnings about unparsable values or invalid JSON. Verify the topic filter matches the topic the device publishes to (topics are case sensitive and a leading `/` matters).
- **Metric disappears between messages** – the entry expired; increase `cache.expiration` above the publish interval, or set it to `0` to disable expiration.
- **Empty label value** – the `topic_labels` index is outside the topic range (see above).
- **Check health** – `curl http://localhost:8079/healthcheck`.

## Development

```bash
make test    # unit tests
make check   # golangci-lint
```

Integration tests live in `it/` and run against a real MQTT broker (see the `integration-tests` GitHub workflow); `it/it-config*.yaml` are good examples of working configurations, including broker authentication.
