package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	PollInterval time.Duration `yaml:"poll_interval"`
	Devices      []Device      `yaml:"devices"`
}

type Device struct {
	Name     string        `yaml:"name"`
	Protocol string        `yaml:"protocol"`
	Address  string        `yaml:"address"`
	Port     int           `yaml:"port"`
	Timeout  time.Duration `yaml:"timeout"`
	// TimeoutRetries is how many times a read without reply is sent again.
	TimeoutRetries *int     `yaml:"timeout_retries,omitempty"`
	Flags          []string `yaml:"flags,omitempty"`
	Slaves         []Slave  `yaml:"slaves"`
}

type Slave struct {
	Name      string     `yaml:"name"`
	SlaveID   int        `yaml:"slave_id"`
	Offset    int        `yaml:"offset"`
	Registers []Register `yaml:"modbus_registers"`
}

type Register struct {
	Register     int          `yaml:"register"`
	FunctionCode int          `yaml:"function_code"`
	Name         string       `yaml:"name"`
	Description  string       `yaml:"description"`
	Words        int          `yaml:"words"`
	Datatype     string       `yaml:"datatype"`
	Unit         string       `yaml:"unit"`
	Gain         float64      `yaml:"gain"`
	Flags        RegisterFlag `yaml:"flags,omitempty"`
}

// UnmarshalYAML makes a register without gain keep the number the device sends,
// instead of multiplying it by Go's zero value. An explicit "gain: 0" stays 0.
func (r *Register) UnmarshalYAML(node *yaml.Node) error {
	type plain Register
	p := plain{Gain: 1}
	if err := node.Decode(&p); err != nil {
		return err
	}
	*r = Register(p)
	return nil
}

type RegisterFlag struct {
	ModuleNumber int    `yaml:"module_number,omitempty"`
	ModuleLabel  string `yaml:"module_label,omitempty"`
}

// Values used when the file does not set them.
const (
	DefaultPollInterval   = 60 * time.Second
	DefaultPort           = 502
	DefaultTimeout        = time.Second
	DefaultTimeoutRetries = 1
)

// Retries returns how many times a read that failed may be sent again.
func (d Device) Retries() int {
	if d.TimeoutRetries == nil {
		return DefaultTimeoutRetries
	}
	return max(*d.TimeoutRetries, 0)
}

// datatypeWords is the size of each numeric datatype, in registers.
var datatypeWords = map[string]int{
	"U8": 1, "U16": 1, "S16": 1,
	"U32": 2, "S32": 2, "U32LE": 2, "S32LE": 2,
	"F32BE": 2, "F32LE": 2, "F32CDAB": 2, "F32BADC": 2,
	"U64BE": 4, "S64BE": 4, "F64BE": 4,
}

// IsText tells whether a datatype is a string.
func IsText(datatype string) bool {
	return datatype == "UTF8" || datatype == "UTF-8" || datatype == "STRING"
}

// Load reads the file, fills in the default values and leaves out what cannot
// be polled. It returns one problem for each part left out, so that a mistake in
// one register does not stop the others.
func Load(path string) (cfg *Config, problems []string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}

	cfg = &Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, nil, err
	}
	return cfg, cfg.normalize(), nil
}

func (c *Config) normalize() (problems []string) {
	if c.PollInterval <= 0 {
		c.PollInterval = DefaultPollInterval
	}
	devices := make([]Device, 0, len(c.Devices))
	for _, dev := range c.Devices {
		if dev.Port == 0 {
			dev.Port = DefaultPort
		}
		if dev.Timeout <= 0 {
			dev.Timeout = DefaultTimeout
		}
		if dev.Protocol != "modbus-tcp" {
			problems = append(problems, fmt.Sprintf("device=%s: unsupported protocol %q", dev.Name, dev.Protocol))
			continue
		}
		slaves := make([]Slave, 0, len(dev.Slaves))
		for _, slave := range dev.Slaves {
			if slave.SlaveID < 0 || slave.SlaveID > 255 {
				problems = append(problems, fmt.Sprintf("device=%s: slave_id %d is not between 0 and 255", dev.Name, slave.SlaveID))
				continue
			}
			registers := make([]Register, 0, len(slave.Registers))
			for _, reg := range slave.Registers {
				if problem := reg.check(slave.Offset); problem != "" {
					problems = append(problems, fmt.Sprintf("device=%s slave=%d register=%d: %s", dev.Name, slave.SlaveID, reg.Register, problem))
					continue
				}
				registers = append(registers, reg)
			}
			slave.Registers = registers
			slaves = append(slaves, slave)
		}
		dev.Slaves = slaves
		devices = append(devices, dev)
	}
	c.Devices = devices
	return problems
}

// check tells why a register cannot be read, or "" when it can.
func (r Register) check(offset int) string {
	first := r.Register - offset
	size, known := datatypeWords[r.Datatype]
	switch {
	case r.FunctionCode != 3 && r.FunctionCode != 4:
		return fmt.Sprintf("unsupported function_code %d", r.FunctionCode)
	case !known && !IsText(r.Datatype):
		return fmt.Sprintf("unsupported datatype %q", r.Datatype)
	case r.Words < 1 || r.Words > 125:
		return fmt.Sprintf("words %d is not between 1 and 125", r.Words)
	case r.Words < size:
		return fmt.Sprintf("datatype %s needs %d words, not %d", r.Datatype, size, r.Words)
	case first < 0 || first+r.Words-1 > 65535:
		return fmt.Sprintf("address %d (register minus offset) is outside 0 to 65535", first)
	}
	return ""
}
