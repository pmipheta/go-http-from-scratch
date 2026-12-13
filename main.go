package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	idleTimeout    = 5 * time.Second
	maxHeaderBytes = 8 * 1024
	maxBodyBytes   = 1 << 20 // 1 MB
)

type Request struct {
	Method  string
	Path    string
	Version string
	Headers map[string]string
	Query   url.Values
	Body    []byte
}

var statusText = map[int]string{
	200: "OK",
	400: "Bad Request",
	404: "Not Found",
	405: "Method Not Allowed",
	413: "Payload Too Large",
	431: "Request Header Fields Too Large",
	500: "Internal Server Error",
	501: "Not Implemented",
}

// httpError พา status code ติดไปกับ error เพื่อให้ handleConn ตอบได้ถูก
type httpError struct {
	status  int
	message string
}

func (e *httpError) Error() string { return e.message }

func writeResponse(w io.Writer, status int, contentType, body string, keepAlive bool) error {
	text, k := statusText[status]
	if !k {
		text = "Unknown"
	}

	connHeader := "close"
	if keepAlive {
		connHeader = "keep-alive"
	}

	_, err := fmt.Fprintf(w,
		"HTTP/1.1 %d %s\r\n"+
			"Content-Type: %s\r\n"+
			"Content-Length: %d\r\n"+
			"Connection: %s\r\n"+
			"\r\n"+
			"%s",
		status, text, contentType, len(body), connHeader, body)

	return err
}

func read(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func parseRequest(r *bufio.Reader) (*Request, error) {
	line, err := read(r)
	if err != nil {
		return nil, err
	}

	parts := strings.Fields(line)
	if len(parts) != 3 {
		return nil, &httpError{400, fmt.Sprintf("bad request line: %q", line)}
	}

	req := &Request{
		Method:  parts[0],
		Version: parts[2],
		Headers: make(map[string]string),
	}

	u, err := url.ParseRequestURI(parts[1])
	if err != nil {
		return nil, &httpError{400, fmt.Sprintf("bad request URI: %v", err)}
	}
	req.Path = u.Path
	req.Query = u.Query()

	// --- headers ---
	total := len(line)
	for {
		line, err := read(r)
		if err != nil {
			return nil, err
		}

		total += len(line) + 2
		if total > maxHeaderBytes {
			return nil, &httpError{431, "headers too large"}
		}
		if line == "" {
			break
		}

		h, v, ok := strings.Cut(line, ":")
		if !ok {
			return nil, &httpError{400, fmt.Sprintf("bad header: %q", line)}
		}

		req.Headers[strings.ToLower(strings.TrimSpace(h))] = strings.TrimSpace(v)
	}

	// --- body ---
	if strings.Contains(strings.ToLower(req.Headers["transfer-encoding"]), "chunked") {
		return nil, &httpError{501, "chunked encoding not supported"}
	}

	if cl := req.Headers["content-length"]; cl != "" {
		n, err := strconv.Atoi(cl)
		if err != nil || n < 0 {
			return nil, &httpError{400, "invalid Content-Length"}
		}
		if n > maxBodyBytes {
			return nil, &httpError{413, "body too large"}
		}

		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return nil, err
		}
		req.Body = body
	}

	return req, nil
}

// shouldKeepAlive ตัดสินใจว่าจะใช้ connection เดิมต่อหรือปิด
func shouldKeepAlive(req *Request) bool {
	conn := strings.ToLower(req.Headers["connection"])

	// client ขอปิดเสมอ
	if strings.Contains(conn, "close") {
		return false
	}

	// HTTP/1.0 default = close, ต้องขอ keep-alive เอง
	if req.Version == "HTTP/1.0" {
		return strings.Contains(conn, "keep-alive")
	}

	// HTTP/1.1 default = keep-alive
	return true
}

type HandlerFunc func(w io.Writer, req *Request, keepAlive bool)

// routes จับคู่ path → method → handler
var routes = map[string]map[string]HandlerFunc{
	"/":      {"GET": home},
	"/hello": {"GET": hello},
	"/time":  {"GET": currentTime},
	"/echo":  {"POST": echo},
}

func route(w io.Writer, req *Request, keepAlive bool) {
	methods, ok := routes[req.Path]
	if !ok {
		writeResponse(w, 404, "text/plain; charset=utf-8", "not found\n", keepAlive)
		return
	}

	handler, ok := methods[req.Method]
	if !ok {
		writeResponse(w, 405, "text/plain; charset=utf-8", "method not allowed\n", keepAlive)
		return
	}

	handler(w, req, keepAlive)
}

func home(w io.Writer, req *Request, keepAlive bool) {
	writeResponse(w, 200, "text/html; charset=utf-8",
		"<h1>Home</h1><p>go-http-from-scratch</p>\n", keepAlive)
}

func hello(w io.Writer, req *Request, keepAlive bool) {
	name := req.Query.Get("name")
	if name == "" {
		name = "world"
	}
	writeResponse(w, 200, "text/plain; charset=utf-8", "hello "+name+"\n", keepAlive)
}

func currentTime(w io.Writer, req *Request, keepAlive bool) {
	writeResponse(w, 200, "text/plain; charset=utf-8",
		time.Now().Format(time.RFC3339)+"\n", keepAlive)
}

// echo ตอบกลับ body ที่ client ส่งมา (POST)
func echo(w io.Writer, req *Request, keepAlive bool) {
	writeResponse(w, 200, "text/plain; charset=utf-8", string(req.Body), keepAlive)
}

func handleConn(c net.Conn) {
	defer c.Close()

	// สร้าง reader ครั้งเดียวต่อ connection (ห้ามสร้างใน loop)
	br := bufio.NewReader(c)

	for {
		// deadline ใหม่ทุก request = idle timeout ระหว่าง request
		_ = c.SetReadDeadline(time.Now().Add(idleTimeout))

		req, err := parseRequest(br)
		if err != nil {
			// client ปิด connection ตามปกติ
			if errors.Is(err, io.EOF) {
				return
			}

			// เงียบเกิน 5 วิ → ปิดเงียบ ๆ
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				log.Printf("idle timeout: %s", c.RemoteAddr())
				return
			}

			// เลือก status ตามชนิด error (400 / 413 / 431)
			status := 400
			message := "bad request"
			var he *httpError
			if errors.As(err, &he) {
				status = he.status
				message = he.message
			}

			log.Printf("parse error from %s: %v", c.RemoteAddr(), err)
			_ = writeResponse(c, status, "text/plain; charset=utf-8", message+"\n", false)
			return
		}

		keepAlive := shouldKeepAlive(req)

		log.Printf("%s %s %s (UA: %s)",
			req.Method, req.Path, req.Version, req.Headers["user-agent"])

		route(c, req, keepAlive)

		if !keepAlive {
			return
		}
	}
}

func main() {
	ln, err := net.Listen("tcp", ":8080")
	if err != nil {
		log.Fatal(err)
	}
	defer ln.Close()

	var wg sync.WaitGroup

	// graceful shutdown: Ctrl+C (Windows/Linux) หรือ SIGTERM (Linux)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-stop
		log.Println("shutting down: no new connections")
		ln.Close() // ทำให้ Accept() คืน error แล้วออกจาก loop
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				break // listener ถูกปิดจาก signal
			}
			log.Printf("accept: %v", err)
			continue
		}

		wg.Add(1)
		go func(c net.Conn) {
			defer wg.Done()
			handleConn(c)
		}(conn)
	}

	// รอ request ที่กำลังทำงานอยู่ให้จบ (สูงสุด ~idleTimeout)
	wg.Wait()
	log.Println("bye")
}
