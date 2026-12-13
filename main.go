package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"net/url"
	"strings"
	"time"
)

const idleTimeout = 5 * time.Second
const maxHeaderBytes = 8 * 1024

type Request struct {
	Method  string            // เช่น "GET"
	Path    string            // เช่น "/hello"
	Version string            // เช่น "HTTP/1.1"
	Headers map[string]string // เก็บคู่ Key-Value เช่น "Host": "localhost:8080"
	Query   url.Values
}

func read(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')

	if err != nil {
		log.Printf("Error %v", err)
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

func handleConn(c net.Conn) {
	defer c.Close()

	_ = c.SetReadDeadline(time.Now().Add(idleTimeout))
	br := bufio.NewReader(c)

	req, err := parseRequest(br)
	if err != nil {
		log.Printf("parse error from %s: %v", c.RemoteAddr(), err)
		return
	}

	log.Printf("%s %s %s (UA: %s)", req.Method, req.Path, req.Version, req.Headers["user-agent"])

	body := "hello"
	fmt.Fprintf(c, "HTTP/1.1 200 OK\r\n"+
		"Content-Type: text/plain; charset=utf-8\r\n"+
		"Content-Length: %d\r\n"+
		"Connection: close\r\n"+
		"\r\n"+
		"%s", len(body), body)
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
