package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestWriteResponse(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		contentType string
		body        string
		keepAlive   bool
		wantStatus  string
		wantConn    string
	}{
		{
			name:        "200 with keep-alive",
			status:      200,
			contentType: "text/plain; charset=utf-8",
			body:        "hello",
			keepAlive:   true,
			wantStatus:  "HTTP/1.1 200 OK",
			wantConn:    "Connection: keep-alive",
		},
		{
			name:        "404 with close",
			status:      404,
			contentType: "text/plain; charset=utf-8",
			body:        "not found",
			keepAlive:   false,
			wantStatus:  "HTTP/1.1 404 Not Found",
			wantConn:    "Connection: close",
		},
		{
			name:        "unknown status code",
			status:      599,
			contentType: "text/plain",
			body:        "",
			keepAlive:   false,
			wantStatus:  "HTTP/1.1 599 Unknown",
			wantConn:    "Connection: close",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			if err := writeResponse(&buf, tt.status, tt.contentType, tt.body, tt.keepAlive); err != nil {
				t.Fatalf("writeResponse returned error: %v", err)
			}

			got := buf.String()

			if !strings.Contains(got, tt.wantStatus) {
				t.Errorf("status line missing %q in:\n%s", tt.wantStatus, got)
			}
			if !strings.Contains(got, tt.wantConn) {
				t.Errorf("connection header missing %q in:\n%s", tt.wantConn, got)
			}
			if wantCL := fmt.Sprintf("Content-Length: %d", len(tt.body)); !strings.Contains(got, wantCL) {
				t.Errorf("content length missing %q in:\n%s", wantCL, got)
			}

			parts := strings.SplitN(got, "\r\n\r\n", 2)
			if len(parts) != 2 {
				t.Fatalf("response has no header/body separator:\n%s", got)
			}
			if parts[1] != tt.body {
				t.Errorf("body = %q, want %q", parts[1], tt.body)
			}
		})
	}
}

func parseRequestString(t *testing.T, raw string) (*Request, error) {
	t.Helper()
	return parseRequest(bufio.NewReader(strings.NewReader(raw)))
}

func errorStatus(t *testing.T, err error) int {
	t.Helper()

	var he *httpError
	if !errors.As(err, &he) {
		t.Fatalf("expected *httpError, got %T: %v", err, err)
	}
	return he.status
}

func TestParseRequest(t *testing.T) {
	t.Run("GET with query and headers", func(t *testing.T) {
		raw := "GET /hello?name=bank&tag=go&tag=http HTTP/1.1\r\n" +
			"Host: example.com\r\n" +
			"User-Agent: test-client\r\n" +
			"X-Padded:  value  \r\n" +
			"\r\n"

		req, err := parseRequestString(t, raw)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if req.Method != "GET" || req.Path != "/hello" || req.Version != "HTTP/1.1" {
			t.Errorf("request line = %s %s %s", req.Method, req.Path, req.Version)
		}
		if got := req.Query.Get("name"); got != "bank" {
			t.Errorf("Query.Get(name) = %q, want bank", got)
		}
		if got := len(req.Query["tag"]); got != 2 {
			t.Errorf("len(Query[tag]) = %d, want 2", got)
		}
		if got := req.Headers["user-agent"]; got != "test-client" {
			t.Errorf("Headers[user-agent] = %q", got)
		}
		if got := req.Headers["x-padded"]; got != "value" {
			t.Errorf("Headers[x-padded] = %q, want value", got)
		}
		if req.Body != nil {
			t.Errorf("Body = %q, want nil", req.Body)
		}
	})

	t.Run("POST with body", func(t *testing.T) {
		raw := "POST /echo HTTP/1.1\r\nContent-Length: 5\r\n\r\nhello"

		req, err := parseRequestString(t, raw)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(req.Body) != "hello" {
			t.Errorf("Body = %q, want hello", req.Body)
		}
	})

	t.Run("empty path defaults to slash", func(t *testing.T) {
		raw := "GET / HTTP/1.1\r\n\r\n"

		req, err := parseRequestString(t, raw)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if req.Path != "/" {
			t.Errorf("Path = %q, want /", req.Path)
		}
	})
}

func TestParseRequestErrors(t *testing.T) {
	bigHeader := "X-Big: " + strings.Repeat("A", 9000)

	tests := []struct {
		name       string
		raw        string
		wantStatus int
	}{
		{"bad request line", "GARBAGE\r\n\r\n", 400},
		{"bad uri", "GET %zz HTTP/1.1\r\n\r\n", 400},
		{"bad header", "GET / HTTP/1.1\r\nNoColonHere\r\n\r\n", 400},
		{"header too large", "GET / HTTP/1.1\r\n" + bigHeader + "\r\n\r\n", 431},
		{"invalid content length", "POST /echo HTTP/1.1\r\nContent-Length: abc\r\n\r\n", 400},
		{"negative content length", "POST /echo HTTP/1.1\r\nContent-Length: -1\r\n\r\n", 400},
		{"body too large", "POST /echo HTTP/1.1\r\nContent-Length: 2000000\r\n\r\n", 413},
		{"chunked not supported", "POST /echo HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\n", 501},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseRequestString(t, tt.raw)
			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			if got := errorStatus(t, err); got != tt.wantStatus {
				t.Errorf("status = %d, want %d (err: %v)", got, tt.wantStatus, err)
			}
		})
	}
}

func TestShouldKeepAlive(t *testing.T) {
	tests := []struct {
		name    string
		version string
		conn    string
		want    bool
	}{
		{"HTTP/1.1 default keeps alive", "HTTP/1.1", "", true},
		{"HTTP/1.1 explicit close", "HTTP/1.1", "close", false},
		{"HTTP/1.1 mixed tokens", "HTTP/1.1", "keep-alive, Upgrade", true},
		{"HTTP/1.0 default closes", "HTTP/1.0", "", false},
		{"HTTP/1.0 explicit keep-alive", "HTTP/1.0", "keep-alive", true},
		{"case insensitive close", "HTTP/1.1", "Close", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := &Request{
				Version: tt.version,
				Headers: map[string]string{"connection": strings.ToLower(tt.conn)},
			}
			if got := shouldKeepAlive(req); got != tt.want {
				t.Errorf("shouldKeepAlive = %v, want %v", got, tt.want)
			}
		})
	}
}
