![](grafana-dashboard-unbound.png)

# Unbound Prometheus Exporter

A small Prometheus exporter for Unbound DNS resolver statistics, written in Go and packaged as a container image. It speaks Unbound's remote control protocol directly, so it needs no `unbound-control` binary or Docker socket access.

## Features

- **Small**: a single static binary using only the Go standard library
- **Comprehensive Metrics**: query rates, cache performance, recursion times, request lists, memory usage and per-thread statistics
- **Flexible Connection**: TCP or Unix socket, with or without certificates
- **Container Health Check**: reports unhealthy when Unbound cannot be reached
- **Grafana Dashboard**: pre-built dashboard included

## Quick Start

Unbound needs its control interface enabled (see [Unbound Configuration](#unbound-configuration)).

```bash
docker run -d --name unbound-exporter --network host --read-only --cap-drop ALL \
  ghcr.io/itefix/prometheus-unbound-exporter:latest
curl http://localhost:9167/metrics
```

Or with the provided compose file:

```bash
docker compose up -d
```

Both use host networking (Linux) and connect to `127.0.0.1:8953`. To build the image from source, run `docker compose up -d --build`.

## Configuration

The exporter is configured with environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `UNBOUND_HOST` | `127.0.0.1` | Control interface address, or the path of a control socket |
| `UNBOUND_PORT` | `8953` | Control port |
| `UNBOUND_CA` | `` | Server certificate (`unbound_server.pem`) |
| `UNBOUND_CERT` | `` | Control certificate (`unbound_control.pem`) |
| `UNBOUND_KEY` | `` | Control key (`unbound_control.key`) |
| `LISTEN_ADDRESS` | `0.0.0.0` | HTTP server bind address |
| `LISTEN_PORT` | `9167` | HTTP server port |
| `METRICS_PREFIX` | `unbound` | Prometheus metrics prefix |
| `TIMEOUT` | `10` | Seconds to wait for Unbound |

With the compose file, set them in the shell or an `.env` file:

```bash
LISTEN_ADDRESS=192.168.1.10 docker compose up -d
```

### Connecting to Unbound

**Certificates:** if Unbound uses `control-use-cert: yes`, set `UNBOUND_CA`, `UNBOUND_CERT` and `UNBOUND_KEY` and mount the files (see the comments in `docker-compose.yml`). The container runs as UID `65532`, which must be able to read them. Copy the three files to `./certs` and give that user access to the copies. The server key is not needed.

**Unix socket:** mount the directory holding the socket, set `UNBOUND_HOST` to the socket path and make the socket writable for UID `65532`. Set the certificate variables too if Unbound's first `control-interface` is an IP address and certificates are enabled.

Without certificates, anyone who can reach the control port can control Unbound. Keep it on `127.0.0.1` in that case.

### Commands

```bash
docker compose run --rm unbound-exporter test     # check the connection
docker compose run --rm unbound-exporter collect  # print metrics once
```

### Upgrading from 1.x (bash version)

- Stop and remove the old `unbound-exporter` systemd service before starting the container on the same port.
- Containerized Unbound is reached through its control interface; `UNBOUND_CONTAINER`, `UNBOUND_CONTAINER_RUNTIME` and `UNBOUND_CONTROL` are no longer used.
- `/metrics` returns HTTP 503 when Unbound cannot be reached.
- `unbound_zero_ttl_total` is also filled from `num.expired`, which newer Unbound releases report.
- Metric names are unchanged, so existing dashboards keep working.

### Unbound Configuration

Ensure Unbound has the control interface enabled in `/etc/unbound/unbound.conf`:

```
server:
    # ... other settings ...

remote-control:
    control-enable: yes
    control-interface: 127.0.0.1
    control-port: 8953
    control-use-cert: no
```

**Extended Statistics:** the per type, class and response code metrics and the recursion time histogram require `extended-statistics: yes` in the `server:` section. They appear automatically when Unbound reports them.

Restart Unbound after configuration changes:
```bash
sudo systemctl restart unbound
```

## Metrics

The exporter provides the following comprehensive Prometheus metrics:

### Basic Statistics
- `unbound_queries_total` - Total number of queries
- `unbound_cache_hits_total` - Total cache hits  
- `unbound_cache_miss_total` - Total cache misses
- `unbound_prefetch_total` - Total prefetches
- `unbound_recursive_replies_total` - Total recursive replies
- `unbound_uptime_seconds` - Unbound uptime in seconds

### Rate Limiting & Security
- `unbound_queries_ip_ratelimited_total` - Total IP rate limited queries
- `unbound_zero_ttl_total` - Total zero TTL responses

### Performance Metrics
- `unbound_recursion_time_avg_seconds` - Average recursion time
- `unbound_recursion_time_median_seconds` - Median recursion time
- `unbound_tcp_usage` - TCP connection usage

### Request List Statistics
- `unbound_request_list_current` - Current requests in queue
- `unbound_request_list_current_user` - Current user requests in queue
- `unbound_request_list_avg` - Average request list size
- `unbound_request_list_max` - Maximum request list size
- `unbound_request_list_overwritten_total` - Overwritten requests
- `unbound_request_list_exceeded_total` - Exceeded requests

### Memory Usage
- `unbound_memory_cache_rrset_bytes` - RRset cache memory
- `unbound_memory_cache_message_bytes` - Message cache memory
- `unbound_memory_module_iterator_bytes` - Iterator module memory
- `unbound_memory_module_validator_bytes` - Validator module memory
- `unbound_memory_streamwait_bytes` - Stream wait memory

### Thread Statistics (Per-Thread Labels)
- `unbound_thread_queries_total{thread="N"}` - Queries per thread
- `unbound_thread_queries_ip_ratelimited_total{thread="N"}` - IP rate limited queries per thread
- `unbound_thread_cache_hits_total{thread="N"}` - Cache hits per thread
- `unbound_thread_cache_miss_total{thread="N"}` - Cache misses per thread
- `unbound_thread_prefetch_total{thread="N"}` - Prefetches per thread
- `unbound_thread_zero_ttl_total{thread="N"}` - Zero TTL responses per thread
- `unbound_thread_recursive_replies_total{thread="N"}` - Recursive replies per thread

### Thread Performance Metrics
- `unbound_thread_recursion_time_avg_seconds{thread="N"}` - Average recursion time per thread
- `unbound_thread_recursion_time_median_seconds{thread="N"}` - Median recursion time per thread
- `unbound_thread_tcp_usage{thread="N"}` - TCP usage per thread

### Thread Request List Statistics
- `unbound_thread_request_list_avg{thread="N"}` - Average request list size per thread
- `unbound_thread_request_list_max{thread="N"}` - Maximum request list size per thread
- `unbound_thread_request_list_overwritten_total{thread="N"}` - Overwritten requests per thread
- `unbound_thread_request_list_exceeded_total{thread="N"}` - Exceeded requests per thread
- `unbound_thread_request_list_current_all{thread="N"}` - Current requests (all) per thread
- `unbound_thread_request_list_current_user{thread="N"}` - Current requests (user) per thread

### Query Statistics by Labels *(requires extended statistics)*
- `unbound_queries_by_type_total{type="A|AAAA|PTR|..."}` - Queries by type
- `unbound_queries_by_class_total{class="IN|CH|..."}` - Queries by class
- `unbound_answers_by_rcode_total{rcode="NOERROR|NXDOMAIN|..."}` - Answers by response code

### Recursion Time Histogram *(requires extended statistics)*
- `unbound_query_duration_seconds` - Histogram of recursion times (`_bucket`, `_sum`, `_count`)

### Prometheus Configuration

Add jobs to your `prometheus.yml` for single or multiple Unbound instances:

```yaml
scrape_configs:
  # Single instance
  - job_name: 'unbound-exporter'
    static_configs:
      - targets: ['localhost:9167']
    scrape_interval: 30s
    metrics_path: /metrics
    
  # Multiple instances with labels
  - job_name: 'unbound-dns-servers'
    static_configs:
      - targets: ['192.168.1.10:8904', '192.168.1.11:8904']
        labels:
          environment: 'production'
          datacenter: 'dc1'
      - targets: ['192.168.150.1:8904']
        labels:
          environment: 'staging' 
          datacenter: 'dc2'
    scrape_interval: 30s
    metrics_path: /metrics
```

### Grafana Dashboard

Import the provided `grafana-dashboard.json` file into your Grafana instance:

1. Go to Dashboards → Import
2. Upload `grafana-dashboard.json` or copy/paste the JSON content
3. **Configure Data Source**: Select your Prometheus datasource from the dropdown
4. Click "Import"

**Troubleshooting Dashboard Import:**
- If you get "data source was not found" error, ensure your Prometheus datasource is properly configured in Grafana
- Make sure your Prometheus is scraping the Unbound exporter endpoints
- Verify metrics are available by checking: `http://your-grafana/explore` → Select Prometheus → Query `unbound_uptime_seconds`

**Dashboard Features:**
The comprehensive Grafana dashboard includes:
- **Overview Panels**: Uptime, query rates, cache hit rate, total queries
- **Performance Monitoring**: Recursion times, request list statistics
- **Security & Rate Limiting**: IP rate limited queries, zero TTL responses  
- **TCP Usage**: Connection monitoring
- **Per-Thread Analysis**: Detailed thread-level performance breakdowns
- **Multi-Instance Support**: Template variables for filtering by instance and job

**Multi-Instance Support:**
The dashboard includes template variables for monitoring multiple Unbound instances:
- **Instance**: Filter by specific instance (e.g., `192.168.150.1:8904`, `localhost:9167`)
- **Job**: Filter by Prometheus job name

To monitor multiple instances, configure your `prometheus.yml`:
```yaml
scrape_configs:
  - job_name: 'unbound-dns'
    static_configs:
      - targets: 
        - 'localhost:9167'
        - '192.168.150.1:8904'
        - '10.0.1.5:9167'
```

The dashboard supports:
- **Multi-Instance Monitoring**: Automatically discovers all Unbound exporters
- **Flexible Filtering**: Filter by instance (host:port) and job name
- **Multi-Select Variables**: Monitor multiple instances simultaneously
- **Instance Labeling**: All metrics show which instance they come from

Dashboard features:
- Uptime monitoring per instance
- Query rate trends with instance breakdown
- Cache hit rate percentage by server
- Query type and response code distribution
- Memory usage by component per instance
- Thread performance analysis
- Request queue statistics
- Support for any host:port combination (e.g., `192.168.150.1:8904`)

## Troubleshooting

1. **Cannot Connect to Unbound**:
   - Check the logs: `docker logs unbound-exporter`
   - Verify the control interface settings in Unbound
   - Test the connection: `docker exec unbound-exporter /unbound-exporter test`

2. **Connection Reset by Peer**: Unbound expects certificates. Set `UNBOUND_CA`, `UNBOUND_CERT` and `UNBOUND_KEY`.

3. **Port Already in Use**: change `LISTEN_PORT`, or stop the other service using the port.

## Development

```bash
go test ./...
docker compose build
```

Pushing a version tag (such as `2.0.0`) builds the image and publishes it to `ghcr.io`.

### Contributing

1. Fork the repository
2. Create a feature branch
3. Test thoroughly
4. Submit a pull request

### License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## Support

- GitHub Issues: [https://github.com/itefix/prometheus-unbound-exporter/issues](https://github.com/itefix/prometheus-unbound-exporter/issues)
- Documentation: This README

## Alternatives

- [unbound_exporter](https://github.com/letsencrypt/unbound_exporter)
- Custom telegraf configurations
