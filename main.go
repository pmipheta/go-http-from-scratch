package main

import (
	"bufio"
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

func writeResponse(w io.Writer, status int, contentType string, body string) error {
	text, k := statusText[status]
	if !k {
		text = "Unknown"
	}

	_, err := fmt.Fprintf(w,
		"HTTP/1.1 %d %s\r\n"+
			"Content-Type: %s\r\n"+
			"Content-Length: %d\r\n"+
			"Connection: close\r\n"+
			"\r\n"+
			"%s",
		status, text, contentType, len(body), body)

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
		log.Printf("Error %v: ", err)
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

type HandlerFunc func(w io.Writer, req *Request)

// route เลือก handler ตาม path แล้วค่อยเช็ค method
func route(w io.Writer, req *Request) {
	var handler HandlerFunc

	switch req.Path {
	case "/":
		handler = home
	case "/hello":
		handler = hello
	case "/time":
		handler = currentTime
	default:
		writeResponse(w, 404, "text/plain; charset=utf-8", "not found\n")
		return
	}

	// ทุก route ตอนนี้รองรับแค่ GET
	if req.Method != "GET" {
		writeResponse(w, 405, "text/plain; charset=utf-8", "method not allowed\n")
		return
	}

	handler(w, req)
}

func home(w io.Writer, req *Request) {
	writeResponse(w, 200, "text/html; charset=utf-8",
		"<h1>Home</h1><p>go-http-from-scratch</p>\n")
}

func hello(w io.Writer, req *Request) {
	name := req.Query.Get("name")
	if name == "" {
		name = "world"
	}
	writeResponse(w, 200, "text/plain; charset=utf-8", "hello "+name+"\n")
}

func currentTime(w io.Writer, req *Request) {
	writeResponse(w, 200, "text/plain; charset=utf-8",
		time.Now().Format(time.RFC3339)+"\n")
}

func handleConn(c net.Conn) {
	defer c.Close()

	_ = c.SetReadDeadline(time.Now().Add(idleTimeout))
	br := bufio.NewReader(c)

	req, err := parseRequest(br)
	if err != nil {
		log.Printf("parse error from %s: %v", c.RemoteAddr(), err)
		_ = writeResponse(c, 400, "text/plain; charset=utf-8", "bad request\n")
		return
	}

	log.Printf("%s %s %s (UA: %s)", req.Method, req.Path, req.Version, req.Headers["user-agent"])

	route(c, req)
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
