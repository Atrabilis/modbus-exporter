package modbus

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"time"
)

// Function codes of the Modbus Application Protocol, V1.1b3.
const (
	fnReadHoldingRegisters = 0x03
	fnReadInputRegisters   = 0x04
	exceptionBit           = 0x80
)

// Exception codes that ask to try again: the server is busy, or a gateway got
// no reply from the device behind it.
const (
	exceptionBusy          = 0x06
	exceptionGatewayTarget = 0x0B
)

const (
	mbapHeaderSize = 7
	maxADUSize     = 260
	// maxRegisters is the most registers one read may ask for.
	maxRegisters = 125
)

// reopenDelay is the pause before opening again a connection that the other
// side closed, so that a server that refuses clients is not flooded.
const reopenDelay = 100 * time.Millisecond

// client is a read-only Modbus TCP client over one connection, with one request
// at a time. It opens the connection again when the other side closes it.
//
// A reply belongs to the request with its transaction id (Modbus Messaging on
// TCP/IP Implementation Guide V1.0b, 4.4.1.3): servers shared by several
// clients may deliver late replies, or the ones of another client.
type client struct {
	address string
	timeout time.Duration
	conn    net.Conn
	// Starts at a random value: clients that count from 1 could otherwise
	// take a reply of each other for their own.
	transactionID uint16
}

func newClient(address string, timeout time.Duration) *client {
	var id [2]byte
	_, _ = rand.Read(id[:]) // never fails since Go 1.24
	return &client{address: address, timeout: timeout, transactionID: binary.BigEndian.Uint16(id[:])}
}

func (c *client) connect() error {
	if c.conn != nil {
		return nil
	}
	// Go enables TCP_NODELAY and keep-alive by default, as the guide asks.
	conn, err := net.DialTimeout("tcp", c.address, c.timeout)
	if err != nil {
		return err
	}
	c.conn = conn
	return nil
}

func (c *client) close() {
	if c.conn != nil {
		_ = c.conn.Close()
		c.conn = nil
	}
}

// read returns the data of quantity registers, always 2*quantity bytes.
func (c *client) read(unit, function byte, address, quantity uint16) ([]byte, error) {
	if quantity < 1 || quantity > maxRegisters {
		return nil, fmt.Errorf("quantity %d must be between 1 and %d", quantity, maxRegisters)
	}
	data, err := c.exchange(unit, function, address, quantity)
	if closedByPeer(err) {
		// Reading twice is harmless, so the request is sent again once.
		time.Sleep(reopenDelay)
		data, err = c.exchange(unit, function, address, quantity)
	}
	return data, err
}

// exchange sends a request once. After an error that closed the connection or
// left it in the middle of a frame, the next request opens another one.
func (c *client) exchange(unit, function byte, address, quantity uint16) ([]byte, error) {
	if err := c.connect(); err != nil {
		return nil, err
	}
	c.transactionID++
	adu := binary.BigEndian.AppendUint16(make([]byte, 0, 12), c.transactionID)
	adu = append(adu, 0, 0, 0, 6, unit, function) // protocol id, length, unit and function
	adu = binary.BigEndian.AppendUint16(adu, address)
	adu = binary.BigEndian.AppendUint16(adu, quantity)
	if err := c.conn.SetDeadline(time.Now().Add(c.timeout)); err != nil {
		c.close()
		return nil, err
	}
	if _, err := c.conn.Write(adu); err != nil {
		c.close()
		return nil, err
	}

	var foreign error
	for {
		reply, started, err := readFrame(c.conn)
		if err != nil {
			if !isTimeout(err) || started { // the rest of the frame would be read as the next one
				c.close()
			}
			if isTimeout(err) && foreign != nil {
				err = foreign
			}
			return nil, err
		}
		if id := binary.BigEndian.Uint16(reply); id != c.transactionID {
			foreign = &foreignReplyError{fmt.Sprintf("response transaction id %d does not match request %d", id, c.transactionID)}
			continue
		}
		return replyData(reply[mbapHeaderSize-1:], unit, function, 2*int(quantity))
	}
}

// replyData checks the unit id and the PDU of a reply and returns its data.
func replyData(b []byte, unit, function byte, want int) ([]byte, error) {
	pdu := b[1:]
	switch {
	case b[0] != unit:
		return nil, fmt.Errorf("response unit id %d does not match request %d", b[0], unit)
	case pdu[0] == function|exceptionBit && len(pdu) == 2:
		return nil, &exceptionError{function: function, code: pdu[1]}
	case pdu[0] != function:
		return nil, fmt.Errorf("response function %d does not match request %d", pdu[0], function)
	case len(pdu) != 2+want || int(pdu[1]) != want:
		return nil, fmt.Errorf("response of %d data bytes announced as %d, want %d", len(pdu)-2, pdu[1], want)
	}
	return pdu[2:], nil
}

// readFrame reads one frame. started tells whether part of it was consumed.
func readFrame(r io.Reader) (adu []byte, started bool, err error) {
	header := make([]byte, mbapHeaderSize, maxADUSize)
	if n, err := io.ReadFull(r, header); err != nil {
		return nil, n > 0, err
	}
	if id := binary.BigEndian.Uint16(header[2:]); id != 0 {
		return nil, true, &frameError{fmt.Sprintf("invalid protocol id %d in response header", id)}
	}
	// The length counts the unit id, already read, and the PDU.
	length := int(binary.BigEndian.Uint16(header[4:]))
	if length < 3 || length > maxADUSize-mbapHeaderSize+1 {
		return nil, true, &frameError{fmt.Sprintf("invalid length %d in response header", length)}
	}
	adu = header[:mbapHeaderSize+length-1]
	if _, err := io.ReadFull(r, adu[mbapHeaderSize:]); err != nil {
		return nil, true, err
	}
	return adu, true, nil
}

// exceptionError is a reply that rejects the request.
type exceptionError struct{ function, code byte }

var exceptionNames = map[byte]string{
	0x01: "illegal function",
	0x02: "illegal data address",
	0x03: "illegal data value",
	0x04: "server device failure",
	0x05: "acknowledge",
	0x06: "server device busy",
	0x08: "memory parity error",
	0x0A: "gateway path unavailable",
	0x0B: "gateway target device failed to respond",
}

func (e *exceptionError) Error() string {
	name := exceptionNames[e.code]
	if name == "" {
		name = "unknown"
	}
	return fmt.Sprintf("exception %d (%s), function %d", e.code, name, e.function)
}

// foreignReplyError is the error of a request whose time ran out while only
// replies to other requests arrived.
type foreignReplyError struct{ text string }

func (e *foreignReplyError) Error() string { return e.text }

// frameError is a frame that arrived damaged.
type frameError struct{ text string }

func (e *frameError) Error() string { return e.text }

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// closedByPeer tells whether the other side closed the connection.
func closedByPeer(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

// isNoReply tells whether the device did not answer a request, as opposed to
// answering with an error.
func isNoReply(err error) bool {
	var foreign *foreignReplyError
	var op *net.OpError
	return isTimeout(err) || closedByPeer(err) || errors.As(err, &foreign) ||
		(errors.As(err, &op) && op.Op == "dial")
}

// retryable tells whether another try can solve err. A closed connection is not
// here: read already tried again.
func retryable(err error) bool {
	var foreign *foreignReplyError
	var damaged *frameError
	var exception *exceptionError
	return isTimeout(err) || errors.As(err, &foreign) || errors.As(err, &damaged) ||
		(errors.As(err, &exception) && (exception.code == exceptionBusy || exception.code == exceptionGatewayTarget))
}
