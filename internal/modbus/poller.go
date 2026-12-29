package modbus

import (
	"context"
	"log"
	"net"
	"strconv"
	"time"

	"github.com/atrabilis/modbus-exporter/internal/config"
	"github.com/atrabilis/modbus-exporter/internal/store"
)

type Poller struct {
	cfg   *config.Config
	store *store.Store
	debug bool
}

func NewPoller(cfg *config.Config, store *store.Store, debug bool) *Poller {
	return &Poller{
		cfg:   cfg,
		store: store,
		debug: debug,
	}
}

func (p *Poller) Run(ctx context.Context) {
	ticker := time.NewTicker(p.cfg.PollInterval)
	defer ticker.Stop()

	// primer poll inmediato
	p.pollOnce()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.pollOnce()
		}
	}
}

// maxUnanswered is how many consecutive reads may stay without reply before the
// next ones are tried only once, so that a device that is off does not make the
// poll longer. The retries come back with the first reply.
const maxUnanswered = 3

func (p *Poller) pollOnce() {
	for _, dev := range p.cfg.Devices {
		p.pollDevice(dev)
	}
}

func (p *Poller) pollDevice(dev config.Device) {
	addr := net.JoinHostPort(dev.Address, strconv.Itoa(dev.Port))
	c := newClient(addr, dev.Timeout)
	defer c.close()

	err := c.connect()
	for retries := 0; isTimeout(err) && retries < dev.Retries(); retries++ {
		err = c.connect()
	}
	if err != nil {
		log.Printf("modbus: device=%s addr=%s connect error: %v", dev.Name, addr, err)
		return
	}
	p.debugf("modbus: device=%s addr=%s connected", dev.Name, addr)

	unanswered := 0
	for _, slave := range dev.Slaves {
		p.debugf("modbus: device=%s slave=%d start", dev.Name, slave.SlaveID)

		for _, reg := range slave.Registers {
			effective := reg.Register - slave.Offset
			p.debugf("modbus: device=%s slave=%d register=%d effective=%d words=%d function=%d",
				dev.Name, slave.SlaveID, reg.Register, effective, reg.Words, reg.FunctionCode)

			// config.Load leaves only registers that fit in a request.
			read := func() ([]byte, error) {
				return c.read(byte(slave.SlaveID), byte(reg.FunctionCode), uint16(effective), uint16(reg.Words))
			}
			raw, err := read()
			for retries := 0; retryable(err) && unanswered < maxUnanswered && retries < dev.Retries(); retries++ {
				raw, err = read()
			}
			if isNoReply(err) {
				unanswered++
			} else {
				unanswered = 0
			}
			if err != nil {
				log.Printf("modbus: read error device=%s slave=%d register=%d: %v", dev.Name, slave.SlaveID, reg.Register, err)
				continue
			}
			p.save(dev, slave, reg, raw)
		}
	}
}

// save decodes the reply of a register and stores it.
func (p *Poller) save(dev config.Device, slave config.Slave, reg config.Register, raw []byte) {
	sample := store.Sample{
		Value:        1,
		Timestamp:    time.Now().UTC(),
		Device:       dev.Name,
		SlaveID:      slave.SlaveID,
		SlaveName:    slave.Name,
		Register:     reg.Register,
		Name:         reg.Name,
		Unit:         reg.Unit,
		IpAddress:    dev.Address,
		ModuleNumber: reg.Flags.ModuleNumber,
		ModuleLabel:  reg.Flags.ModuleLabel,
	}
	if config.IsText(reg.Datatype) {
		decoded := UTF8(raw)
		sample.StringValue = &decoded
		p.debugf("modbus: device=%s slave=%d register=%d name=%s value=%q (UTF8)",
			dev.Name, slave.SlaveID, reg.Register, reg.Name, decoded)
	} else {
		value, ok := decode(reg.Datatype, raw)
		if !ok {
			log.Printf("modbus: unsupported datatype device=%s slave=%d register=%d datatype=%s",
				dev.Name, slave.SlaveID, reg.Register, reg.Datatype)
			return
		}
		sample.Value = value * reg.Gain
		p.debugf("modbus: device=%s slave=%d register=%d name=%s value=%.6f %s",
			dev.Name, slave.SlaveID, reg.Register, reg.Name, sample.Value, reg.Unit)
	}
	p.store.Set(sample)
}

func (p *Poller) debugf(format string, args ...any) {
	if p.debug {
		log.Printf(format, args...)
	}
}

func decode(datatype string, raw []byte) (float64, bool) {
	switch datatype {

	// ---- Integer ----
	case "U8":
		return float64(U8(raw)), true

	case "U16":
		return float64(U16(raw)), true

	case "S16":
		return float64(S16(raw)), true

	case "U32":
		return float64(U32(raw)), true

	case "S32":
		return float64(S32(raw)), true

	case "U32LE":
		return float64(U32LE(raw)), true

	case "S32LE":
		return float64(S32LE(raw)), true

	case "U64BE":
		return float64(U64BE(raw)), true

	case "S64BE":
		return float64(S64BE(raw)), true

	// ---- Float ----
	case "F32BE":
		return float64(F32BE(raw)), true

	case "F32LE":
		return float64(F32LE(raw)), true

	case "F32CDAB":
		return float64(F32CDAB(raw)), true

	case "F32BADC":
		return float64(F32BADC(raw)), true

	case "F64BE":
		return F64BE(raw), true

	default:
		return 0, false
	}
}
