package modbus

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/atrabilis/modbus-exporter/internal/config"
	"github.com/atrabilis/modbus-exporter/internal/store"
)

const testTimeout = 150 * time.Millisecond

// serve accepts connections and hands every request to handle, with its number
// counting from 0. handle returns false to close the connection.
func serve(t *testing.T, handle func(conn net.Conn, n int, req []byte) bool) (port int, conns, requests *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	conns, requests = &atomic.Int32{}, &atomic.Int32{}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			go func() {
				defer func() { _ = conn.Close() }()
				for {
					req := make([]byte, 12)
					if _, err := io.ReadFull(conn, req); err != nil {
						return
					}
					if !handle(conn, int(requests.Add(1))-1, req) {
						return
					}
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, conns, requests
}

// reply answers a request for one register with value.
func reply(req []byte, value uint16) []byte {
	return binary.BigEndian.AppendUint16([]byte{req[0], req[1], 0, 0, 0, 5, req[6], req[7], 2}, value)
}

// poll reads registers 1 to n once, with their own number as the right value,
// and returns what was stored.
func poll(t *testing.T, port, n int, retries *int) map[int]float64 {
	t.Helper()
	slave := config.Slave{Name: "s", SlaveID: 7}
	for i := 1; i <= n; i++ {
		slave.Registers = append(slave.Registers, config.Register{Register: i, FunctionCode: 3, Words: 1, Datatype: "U16", Gain: 1})
	}
	st := store.New()
	NewPoller(&config.Config{Devices: []config.Device{{
		Name: "d", Protocol: "modbus-tcp", Address: "127.0.0.1", Port: port, Timeout: testTimeout,
		TimeoutRetries: retries, Slaves: []config.Slave{slave},
	}}}, st, false).pollOnce()
	out := map[int]float64{}
	for _, s := range st.Snapshot() {
		if s.Value != float64(s.Register) {
			t.Errorf("register %d has the value %v of another one", s.Register, s.Value)
		}
		out[s.Register] = s.Value
	}
	return out
}

func own(conn net.Conn, req []byte) bool {
	_, _ = conn.Write(reply(req, binary.BigEndian.Uint16(req[8:])))
	return true
}

// A reply that arrives after its request was given up must not shift the ones
// that follow.
func TestLateReplyIsNotTakenForTheNextRead(t *testing.T) {
	t.Parallel()
	port, conns, _ := serve(t, func(conn net.Conn, n int, req []byte) bool {
		if n == 0 {
			time.Sleep(testTimeout + 50*time.Millisecond)
		}
		return own(conn, req)
	})
	none := 0
	if got := poll(t, port, 4, &none); len(got) != 3 || got[1] != 0 {
		t.Fatalf("got %v, want every register but the first", got)
	}
	if conns.Load() != 1 {
		t.Fatalf("%d connections, want 1", conns.Load())
	}
}

func TestRepliesOfAnotherClientAreDiscarded(t *testing.T) {
	t.Parallel()
	port, _, _ := serve(t, func(conn net.Conn, _ int, req []byte) bool {
		other := reply(req, 999)
		binary.BigEndian.PutUint16(other, binary.BigEndian.Uint16(req)+7)
		_, _ = conn.Write(other)
		return own(conn, req)
	})
	if got := poll(t, port, 3, nil); len(got) != 3 {
		t.Fatalf("got %v, want 3 registers", got)
	}
}

func TestReadWithoutReplyIsSentAgain(t *testing.T) {
	t.Parallel()
	port, _, _ := serve(t, func(conn net.Conn, n int, req []byte) bool {
		return n%2 == 0 || own(conn, req)
	})
	if got := poll(t, port, 3, nil); len(got) != 3 {
		t.Fatalf("got %v, want 3 registers", got)
	}
}

func TestClosedConnectionIsOpenedAgain(t *testing.T) {
	t.Parallel()
	port, conns, _ := serve(t, func(conn net.Conn, n int, req []byte) bool {
		return n != 1 && own(conn, req)
	})
	if got := poll(t, port, 4, nil); len(got) != 4 {
		t.Fatalf("got %v, want 4 registers", got)
	}
	if conns.Load() != 2 {
		t.Fatalf("%d connections, want 2", conns.Load())
	}
}

// Three reads with one retry each, and then one try per read.
func TestSilentDeviceStopsTheRetries(t *testing.T) {
	t.Parallel()
	port, _, requests := serve(t, func(net.Conn, int, []byte) bool { return true })
	if got := poll(t, port, 6, nil); len(got) != 0 {
		t.Fatalf("got %v, want nothing", got)
	}
	if n := requests.Load(); n != 3*2+3 {
		t.Fatalf("%d requests, want 9", n)
	}
}

func TestRepliesThatDoNotFitTheRequest(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		body []byte // from the protocol id on
		want string
	}{
		"unit":        {[]byte{0, 0, 0, 5, 9, 3, 2, 0, 1}, "unit id"},
		"function":    {[]byte{0, 0, 0, 5, 7, 4, 2, 0, 1}, "function"},
		"size":        {[]byte{0, 0, 0, 7, 7, 3, 4, 0, 1, 0, 2}, "want 2"},
		"byte count":  {[]byte{0, 0, 0, 5, 7, 3, 9, 0, 1}, "announced as 9"},
		"protocol id": {[]byte{0, 1, 0, 5, 7, 3, 2, 0, 1}, "protocol id"},
		"length":      {[]byte{0, 0, 9, 9, 7, 3, 2, 0, 1}, "invalid length"},
		"exception":   {[]byte{0, 0, 0, 3, 7, 0x83, 2}, "exception 2 (illegal data address), function 3"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			port, _, _ := serve(t, func(conn net.Conn, _ int, req []byte) bool {
				_, _ = conn.Write(append(req[:2:2], tc.body...))
				return true
			})
			c := newClient((&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}).String(), testTimeout)
			defer c.close()
			if _, err := c.read(7, 3, 1, 1); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// Only the exceptions that mean "try later" are asked again.
func TestExceptionsThatAreRetried(t *testing.T) {
	t.Parallel()
	for code, want := range map[byte]int32{2: 1, 6: 2, 11: 2} {
		port, _, requests := serve(t, func(conn net.Conn, _ int, req []byte) bool {
			_, _ = conn.Write([]byte{req[0], req[1], 0, 0, 0, 3, req[6], req[7] | 0x80, code})
			return true
		})
		poll(t, port, 1, nil)
		if n := requests.Load(); n != want {
			t.Errorf("exception %d: %d requests, want %d", code, n, want)
		}
	}
}
