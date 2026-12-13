package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"strings"
	"time"
)

const idleTimeout = 5 * time.Second
const maxHeaderBytes = 8 * 1024

type Request struct {
	Method  string
	Path    string
	Version string
	Headers map[string]string
	Query   url.Values
}

var statusText = map[int]string{
	200: "OK",
	400: "Bad Request",
	404: "Not Found",
	405: "Method Not Allowed",
	431: "Request Header Fields Too Large",
	500: "Internal Server Error",
}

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
		return nil, fmt.Errorf("bad request line: %q", line)
	}

	req := &Request{
		Method:  parts[0],
		Version: parts[2],
		Headers: make(map[string]string),
	}

	u, err := url.ParseRequestURI(parts[1])
	if err != nil {
		return nil, fmt.Errorf("bad request URI: %w", err)
	}
	req.Path = u.Path
	req.Query = u.Query()

	total := len(line)

	for {
		line, err := read(r)

		if err != nil {
			return nil, err
		}

		total += len(line) + 2

		if total > maxHeaderBytes {
			return nil, fmt.Errorf("headers too large (> %d bytes)", maxHeaderBytes)
		}
		if line == "" {
			break
		}

		h, v, ok := strings.Cut(line, ":")

		if !ok {
			return nil, fmt.Errorf("bad header: %q", line)
		}

		req.Headers[strings.ToLower(strings.TrimSpace(h))] = strings.TrimSpace(v)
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

// route เลือก handler ตาม path แล้วค่อยเช็ค method
func route(w io.Writer, req *Request, keepAlive bool) {
	var handler HandlerFunc

	switch req.Path {
	case "/":
		handler = home
	case "/hello":
		handler = hello
	case "/time":
		handler = currentTime
	default:
		writeResponse(w, 404, "text/plain; charset=utf-8", "not found\n", keepAlive)
		return
	}

	// ทุก route ตอนนี้รองรับแค่ GET
	if req.Method != "GET" {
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

			// request ผิดรูป → 400 แล้วปิด
			log.Printf("parse error from %s: %v", c.RemoteAddr(), err)
			_ = writeResponse(c, 400, "text/plain; charset=utf-8", "bad request\n", false)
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

	for {
		conn, err := ln.Accept()
		if err != nil {
			log.Printf("accept: %v", err)
			continue
		}

		go handleConn(conn)
	}
}
