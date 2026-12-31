# Changelog

Releases follow [Semantic Versioning](https://semver.org/). Before 1.0.0, MINOR versions may change metrics or configuration.

## Unreleased

### Changed

- A register without `gain` now exposes the number the device sends (`gain: 1`). Before, it was multiplied by 0 and exposed as 0 without any warning. Files that set `gain` are not affected.

## v0.2.0 (2026-12-29)

Review of the exporter against the Modbus specifications. Metrics and existing configuration files keep working.

### Added

- A connection closed by the device is opened again and the read is repeated once. Before, every later read of the poll failed.
- `timeout_retries` per device, `1` by default: a connection attempt or a read without reply is tried again. It also covers damaged frames and the exceptions 6 (busy) and 11 (gateway target without reply). Retries stop after three reads in a row without reply, so a device that is off adds little time to the poll.
- What cannot be polled is reported once at start and left out: an unknown protocol, datatype or function code, an address outside 0 to 65535, a `slave_id` above 255, more than 125 registers in one read, and fewer `words` than the datatype needs. Before, the numbers were cut, or the value was exposed as 0.
- `poll_interval`, `port` and `timeout` are optional and default to `60s`, `502` and `1s`.

### Changed

- A reply with another transaction id is discarded and the exporter keeps waiting for its own, as the Modbus Messaging on TCP/IP guide asks (4.4.1.3). Before, one late reply made every later read of the poll fail.
- Transaction ids start at a random number, so that a reply of another client that also counts from 1 is not taken for an own one.
- `github.com/goburrow/modbus` is no longer a dependency. The text of some errors changed.
