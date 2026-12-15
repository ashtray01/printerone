package receiver

import (
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/ashtray01/printerone/internal/config"
)

func freeTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func TestServerLogsConnectionJobAndPrint(t *testing.T) {
	c := config.Default()
	c.ListenAddress = "127.0.0.1"
	c.Port = freeTCPPort(t)
	logLines := make(chan string, 20)
	printed := make(chan []byte, 1)
	releasePrint := make(chan struct{}, 1)
	defer close(releasePrint)
	server := New(c, func(data []byte) error {
		<-releasePrint
		printed <- append([]byte(nil), data...)
		return nil
	}, func(line string) { logLines <- line })
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Stop()

	conn, err := net.DialTCP("tcp", nil, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: c.Port})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("test print job")); err != nil {
		t.Fatal(err)
	}
	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("expected the socket to close before printing, got %v", err)
	}
	releasePrint <- struct{}{}

	select {
	case <-printed:
	case <-time.After(2 * time.Second):
		t.Fatal("print callback was not called")
	}

	wanted := map[string]bool{"[CONNECT]": false, "[RECEIVE]": false, "[PRINT]": false, "[DISCONNECT]": false}
	deadline := time.After(2 * time.Second)
	for {
		complete := true
		for _, found := range wanted {
			complete = complete && found
		}
		if complete {
			return
		}
		select {
		case line := <-logLines:
			for marker := range wanted {
				if strings.Contains(line, marker) {
					wanted[marker] = true
				}
			}
		case <-deadline:
			t.Fatalf("missing log events: %#v", wanted)
		}
	}
}

func TestReadJobProcessesBufferedDataAfterIdleTimeout(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()

	go func() { _, _ = client.Write([]byte("complete job without EOF")) }()
	data, timedOut, err := readJob(server, 1024, 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if !timedOut {
		t.Fatal("expected idle timeout to terminate buffered job")
	}
	if got := string(data); got != "complete job without EOF" {
		t.Fatalf("data=%q", got)
	}
}

func TestReadJobRejectsOversizedJob(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()

	go func() {
		_, _ = client.Write([]byte("12345"))
		_ = client.Close()
	}()
	_, _, err := readJob(server, 4, time.Second)
	if !errors.Is(err, errJobTooLarge) {
		t.Fatalf("err=%v", err)
	}
}

func TestServerHandlesInterruptedRead(t *testing.T) {
	reset := &net.OpError{Op: "read", Net: "tcp", Err: tcpResetError}
	otherError := errors.New("connection aborted")
	for _, tc := range []struct {
		name    string
		payload string
		err     error
		printed bool
		message string
	}{
		{name: "reset before job data", err: reset, message: "before job data"},
		{name: "reset after unframed data", payload: "buffered job", err: reset, printed: true, message: "completeness is unverified"},
		{name: "reset after complete PJL job", payload: "\x1b%-12345X@PJL ENTER LANGUAGE=PCL\r\npage\x1b%-12345X", err: reset, printed: true, message: "framed job is complete"},
		{name: "reset after incomplete PJL job", payload: "\x1b%-12345X@PJL ENTER LANGUAGE=PCL\r\npartial", err: reset, message: "Incomplete RAW job"},
		{name: "EOF after incomplete PJL job", payload: "\x1b%-12345X@PJL ENTER LANGUAGE=PCL\r\npartial", err: io.EOF, message: "Incomplete RAW job"},
		{name: "PJL query is ignored", payload: "\x1b%-12345X@PJL INFO ID\r\n\x1b%-12345X", err: io.EOF, message: "Ignored PJL status request"},
		{name: "other read error", payload: "partial job", err: otherError, message: "failed after 11 bytes. Job was not queued"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverConn, clientConn := net.Pipe()
			defer clientConn.Close()
			conn := readOverrideConn{serverConn, io.MultiReader(strings.NewReader(tc.payload), iotest.ErrReader(tc.err))}
			c := config.Default()
			var logs []string
			var printed []byte
			server := New(c, func(data []byte) error {
				printed = data
				return nil
			}, func(line string) { logs = append(logs, line) })
			server.handle(conn, c)

			if tc.printed {
				if string(printed) != tc.payload {
					t.Fatalf("printed %q, want %q", printed, tc.payload)
				}
			} else if printed != nil {
				t.Fatalf("interrupted job reached the print callback: %q", printed)
			}
			if !strings.Contains(strings.Join(logs, "\n"), tc.message) {
				t.Fatalf("expected %q in logs: %v", tc.message, logs)
			}
		})
	}
}

type readOverrideConn struct {
	net.Conn
	reader io.Reader
}

func (c readOverrideConn) Read(p []byte) (int, error) {
	return c.reader.Read(p)
}

func TestBusyPortRestoresListener(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	cfg := config.Default()
	cfg.ListenAddress = "127.0.0.1"
	cfg.Port = freeTCPPort(t)
	s := New(cfg, nil, nil)
	if err = s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	next := cfg
	next.Port = busy.Addr().(*net.TCPAddr).Port
	if s.Apply(next) == nil {
		t.Fatal("busy port accepted")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil || s.config.Port != cfg.Port || s.listener.Addr().(*net.TCPAddr).Port != cfg.Port {
		t.Fatal("previous listener lost")
	}
}
