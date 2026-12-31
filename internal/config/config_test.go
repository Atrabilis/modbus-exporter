package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func load(t *testing.T, text string) (*Config, []string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, problems, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, problems
}

func TestDefaults(t *testing.T) {
	cfg, problems := load(t, `
devices:
  - {name: a, protocol: modbus-tcp, address: 10.0.0.1}
  - {name: b, protocol: modbus-tcp, address: 10.0.0.2, port: 1502, timeout: 3s, timeout_retries: 0}
`)
	if len(problems) != 0 || cfg.PollInterval != time.Minute {
		t.Fatalf("problems=%v interval=%v", problems, cfg.PollInterval)
	}
	a, b := cfg.Devices[0], cfg.Devices[1]
	if a.Port != 502 || a.Timeout != time.Second || a.Retries() != 1 {
		t.Errorf("defaults: %+v, retries %d", a, a.Retries())
	}
	if b.Port != 1502 || b.Timeout != 3*time.Second || b.Retries() != 0 {
		t.Errorf("own values: %+v, retries %d", b, b.Retries())
	}
}

func TestExampleHasNoProblems(t *testing.T) {
	cfg, problems, err := Load("../../config/example.yml")
	if err != nil || len(problems) != 0 || len(cfg.Devices) != 2 {
		t.Fatalf("err=%v problems=%v", err, problems)
	}
}

func TestWhatCannotBePolledIsLeftOut(t *testing.T) {
	cfg, problems := load(t, `
devices:
  - {name: rtu, protocol: modbus-rtu, address: 10.0.0.1}
  - name: d
    protocol: modbus-tcp
    address: 10.0.0.2
    slaves:
      - {slave_id: 256}
      - slave_id: 1
        offset: 1
        modbus_registers:
          - {register: 0, function_code: 3, words: 1, datatype: U16}
          - {register: 65536, function_code: 3, words: 2, datatype: U32}
          - {register: 1, function_code: 1, words: 1, datatype: U16}
          - {register: 2, function_code: 3, words: 1, datatype: F32BE}
          - {register: 3, function_code: 3, words: 1, datatype: U24}
          - {register: 4, function_code: 3, words: 126, datatype: UTF8}
          - {register: 5, function_code: 4, words: 1, datatype: U16}
          - {register: 65536, function_code: 3, words: 1, datatype: U16}
`)
	want := []string{"protocol", "slave_id 256", "address -1", "address 65535", "function_code 1", "needs 2 words", "datatype \"U24\"", "words 126"}
	if len(problems) != len(want) {
		t.Fatalf("problems = %q", problems)
	}
	for i, w := range want {
		if !strings.Contains(problems[i], w) {
			t.Errorf("problem %d = %q, want %q", i, problems[i], w)
		}
	}
	if regs := cfg.Devices[0].Slaves[0].Registers; len(regs) != 2 || regs[0].Register != 5 || regs[1].Register != 65536 {
		t.Errorf("registers kept: %+v", regs)
	}
}

func TestGainDefaultsToOne(t *testing.T) {
	cfg, problems := load(t, `
devices:
  - name: a
    protocol: modbus-tcp
    address: 10.0.0.1
    slaves:
      - slave_id: 1
        modbus_registers:
          - {register: 1, function_code: 3, words: 1, datatype: U16}
          - {register: 2, function_code: 3, words: 1, datatype: U16, gain: 0}
          - {register: 3, function_code: 3, words: 1, datatype: U16, gain: 0.1}
`)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	for i, want := range []float64{1, 0, 0.1} {
		if got := cfg.Devices[0].Slaves[0].Registers[i].Gain; got != want {
			t.Errorf("register %d: gain = %v, want %v", i+1, got, want)
		}
	}
}
