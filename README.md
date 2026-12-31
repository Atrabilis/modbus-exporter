# modbus-exporter

Prometheus exporter for Modbus TCP devices.

`modbus-exporter` polls Modbus devices and exposes metrics over HTTP for Prometheus scraping.

---

## Requirements

Before running:

- Docker (recommended) OR Go >= 1.25
- Network connectivity to Modbus TCP devices
- IP address, port and unit ID of the target device

---

## Supported Platforms

This image is published as a multi-architecture Docker manifest since v0.1.1 and can run on:
- linux/amd64 
- linux/arm64 
- linux/arm/v7 
- linux/arm/v6 
- linux/386 

## Features

- Modbus TCP polling
- YAML-based configuration
- Prometheus `/metrics` endpoint
- `/health` endpoint for liveness
- Structured labels for devices and registers
- Late or foreign replies are discarded, reads without reply are sent again, and closed connections are opened again
- Docker-ready

---

## Quick start (Docker)

1) Create a configuration file:

```bash
nano config.yml
```

2) Run container:

```bash
docker run \
  -p 9105:9105 \
  -v $(pwd)/config.yml:/etc/modbus-exporter/config.yml:ro \
  atrabilis/modbus-exporter:v0.1.0 \
  --config /etc/modbus-exporter/config.yml
```

3) Verify:

```bash
curl http://localhost:9105/health
curl http://localhost:9105/metrics
```

---

## Example metrics output

With a device configured as:

- device: ion_7650
- unit ID: 1
- register: 40162

You should see output similar to:

```
modbus_value{device="ion_7650",slave="1",register="40162",name="freq_mean",unit="Hz",ip_address="192.168.100.8"} 50.000000
modbus_sample_age_seconds{device="ion_7650",slave="1",register="40162",ip_address="192.168.100.8"} 11.645795
```

Meaning:

- modbus_value → last sampled value
- modbus_sample_age_seconds → seconds since last successful poll
- labels identify device, register, unit and IP

---

## Quick start (binary)

Build locally:

```bash
go build -o modbus-exporter ./cmd/modbus-exporter
```

Run:

```bash
./modbus-exporter --config config.yml --debug
```

Metrics:

- http://localhost:9105/metrics

---

## Configuration

Configuration is provided via a YAML file.

Example:

```yaml
poll_interval: 60s

devices:
  - name: "ion_7650"
    protocol: "modbus-tcp"
    address: "192.168.100.8"
    port: 502
    timeout: 1s

    slaves:
      - name: "ion_7650"
        slave_id: 1
        offset: 40001
        modbus_registers:
          - register: 40162
            function_code: 3
            name: "freq_mean"
            description: "Mean frequency"
            words: 1
            datatype: "U16"
            unit: "Hz"
            gain: 0.1
            flags:
              module_number: 16
              module_label: "Amp/freq/unbal"
```

More detailed example:

```yaml
# This configuration defines how Modbus devices are polled
# and how their registers are exposed as Prometheus metrics.
#
# The exporter does not infer offsets, datatypes, or scaling. What cannot be
# polled is logged at start ("config: ...; skipped") and left out.

# Per device:
# - port            : defaults to 502
# - timeout         : wait for a connection or a reply, defaults to 1s
# - timeout_retries : how many times a read without reply is sent again,
#                     defaults to 1. Retries stop after three reads in a row
#                     without reply, until the device answers again.


# Supported datatypes (case-sensitive):
#
# Integer:
#   - U8       : Unsigned 8-bit (low byte)
#   - U16      : Unsigned 16-bit, big-endian
#   - S16      : Signed 16-bit, big-endian
#   - U32      : Unsigned 32-bit, big-endian
#   - S32      : Signed 32-bit, big-endian
#   - U32LE    : Unsigned 32-bit, little-endian by word (CDAB)
#   - S32LE    : Signed 32-bit, little-endian by word
#   - U64BE    : Unsigned 64-bit, big-endian
#   - S64BE    : Signed 64-bit, big-endian
#
# Float:
#   - F32BE    : Float32, big-endian (ABCD)
#   - F32LE    : Float32, little-endian by word (CDAB)
#   - F32CDAB  : Float32, word-swapped
#   - F32BADC  : Float32, byte-swapped
#   - F64BE    : Float64, big-endian
#
# String (same decoding: NUL-terminated / padded UTF-8):
#   - UTF8     : C-style UTF-8 string
#   - UTF-8    : alias, same as UTF8
#   - STRING   : alias, same as UTF8
#
# Notes:
# - Modbus registers are 16-bit words.
# - "words" indicates how many 16-bit registers are read.
# - Offset is applied as: effective_register = register - offset

# Offset semantics:
# - Offset is applied per slave, not per device.
# - Effective Modbus address is computed as:
#     effective_register = register - offset
# - Offset depends on how the vendor documents register maps.
#   Some devices mix 0-based and 1-based addressing across register ranges.
# - It is the user's responsibility to set the correct offset for each slave.

# Words vs datatype:
# - words must match the size required by datatype:
#     * 1 word  -> U8, U16, S16
#     * 2 words -> U32, S32, U32LE, F32*
#     * 4 words -> U64BE, S64BE, F64BE
# - Registers with fewer words than their datatype needs are left out.

# UTF8 / UTF-8 / STRING datatype:
# - UTF8, UTF-8 and STRING registers are read and decoded the same way
#   (C-style NUL-terminated / padded).
# - They are exposed as modbus_register_info, with the text in the "value" label.

# Gain:
# - Gain is applied after decoding the raw register value. Defaults to 1.
# - Final value = decoded_value * gain
# - Use gain to apply scaling factors documented by the vendor.


poll_interval: 60s

devices:
  - name: "ion_7400"
    protocol: "modbus-tcp"
    address: "192.168.1.3"
    port: 502
    timeout: 1s

    slaves:
      - name: "ion_7400_1"
        slave_id: 1
        offset: 1
        modbus_registers:
          - register: 3110
            function_code: 3
            name: "frequency"
            description: "frequency"
            words: 2
            datatype: "F32BE"
            unit: "Hz"
            gain: 1
            flags:

  - name: "ion_7400_2"
    protocol: "modbus-tcp"
    address: "192.168.1.4"
    port: 502
    timeout: 1s

    slaves:
      - name: "ion_7400_2"
        slave_id: 1
        offset: 1
        modbus_registers:
          - register: 3110
            function_code: 3
            name: "frequency"
            description: "frequency"
            words: 2
            datatype: "F32BE"
            unit: "Hz"
            gain: 1
            flags:

  - name: "logger3000"
    protocol: "modbus-tcp"
    address: "192.168.1.205"
    port: 502
    timeout: 1s

    slaves:
      - name: "SG250HX_1"
        slave_id: 1
        offset: 1
        modbus_registers:
          - register: 5008             
            function_code: 4
            name: "internal_temperature"
            description: "Internal temperature"
            words: 1
            datatype: "S16"
            unit: "°C"
            gain: 0.1

      - name: "SG250HX_2"
        slave_id: 2
        offset: 1
        modbus_registers:
          - register: 5008
            function_code: 4
            name: "internal_temperature"
            description: "Internal temperature"
            words: 1
            datatype: "S16"
            unit: "°C"
            gain: 0.1

  - name: "logger3000_2"
    protocol: "modbus-tcp"
    address: "192.168.1.206"
    port: 502
    timeout: 1s

    slaves:
      - name: "SG250HX_8"
        slave_id: 1
        offset: 1
        modbus_registers:
          - register: 5035             
            function_code: 4
            name: "power_factor"
            description: "Power factor"
            words: 1
            datatype: "S16"
            unit: ""
            gain: 0.001
            flags:

      - name: "SG250HX_102"
        slave_id: 3
        offset: 1
        modbus_registers:
          - register: 5001
            function_code: 4
            name: "nominal_active_power"
            description: "Nominal active power"
            words: 1
            datatype: "U16"
            unit: "kW"
            gain: 0.1
            flags:
```

---

## HTTP endpoints

- `/metrics` — Prometheus metrics
- `/health` — process liveness

---

## Docker Compose

Example docker-compose.yml:

```yaml
services:
  modbus-exporter:
    image: atrabilis/modbus-exporter:v0.1.0
    container_name: modbus-exporter

    restart: unless-stopped

    ports:
      - "9105:9105"

    volumes:
      - ./your-config.yml:/your-config.yml:ro

    command:
      - "--config"
      - "your-config.yml"
      - "--debug"

    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:9105/health"]
      interval: 30s
      timeout: 5s
      retries: 3
```

---

## Troubleshooting

- `/health` OK but no metrics:
  - verify IP / port / unit_id
  - check firewall rules
  - run with --debug

- Timeouts:
  - device offline
  - wrong network route
  - Modbus port blocked

- Unexpected values:
  - verify register address and type
  - check scaling factor
  - check byte order

---

## Versioning

This project follows Semantic Versioning.

- 0.x.y — unstable API (metrics/config may change)
- 1.0.0 — stable metrics and configuration

---

## Production notes

- Use versioned Docker tags in production.
- Avoid `latest` in critical systems.
- Restart container after changing configuration.
- Monitor modbus_sample_age_seconds to detect stale devices.
- Since v0.1.5 the image runs as an unprivileged user (UID/GID 65534, `nobody`). The exporter only reads its config
  file, listens on port 9105 and opens outbound Modbus TCP connections, so it also works with a read-only root
  filesystem, all capabilities dropped and `no-new-privileges`. The mounted config file must be readable by that user
  (for example mode `0644`).

---

## Docker images

Images are published in Docker Hub as:

atrabilis/modbus-exporter:<tag>

Tags:

- v0.1.0 → release
- latest → latest stable
- test → development only

---

## Upgrade procedure

1) Update docker-compose image tag.
2) Pull new image:

```bash
docker compose pull
```

3) Restart:

```bash
docker compose up -d
```

---

## Rollback

Revert the image tag to the previous version and restart the container.

---

## Testing

```bash
go vet ./...
go test ./...
```

`cmd/modbus-exporter/e2e_test.go` builds the exporter, runs it against a fake Modbus TCP device (the server from `github.com/simonvetter/modbus`, a test-only dependency) and scrapes `/metrics`. The output is parsed with Prometheus' own text parser (`github.com/prometheus/common/expfmt`, test-only), so any format error that would make Prometheus reject the scrape fails the test. It covers every datatype used in production, a text register padded with NUL, a text register with `0xFF` padding and control characters, and a device that stops answering (the last value stays and `modbus_sample_age_seconds` keeps growing).

`internal/modbus/client_test.go` checks the Modbus client against servers that answer late, answer with the replies of another client, close the connection or stay silent.

`internal/httpserver/server_test.go` has `FuzzLabelValue`: any label value must produce a line Prometheus accepts and reads back unchanged. Its seeds run with `go test`; to explore further:

```bash
go test -run '^$' -fuzz='^FuzzLabelValue$' -fuzztime=30s ./internal/httpserver
```

## License

MIT
