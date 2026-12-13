package main

import (
	"io"
	"log"
	"net"
	"time"
)

const idleTimeout = 5 * time.Second

func handleConn(c net.Conn) {
	defer c.Close()
	buf := make([]byte, 4096)
	for {
		_ = c.SetReadDeadline(time.Now().Add(idleTimeout))
		n, err := c.Read(buf)
		if n > 0 {
			_, y := c.Write(buf[:n])
			if y != nil {
				log.Printf("write: %v", y)
				return
			}
		}
		if err != nil {

			netErr, ok := err.(net.Error)

			if ok {
				if netErr.Timeout() {
					log.Printf("timeout: %s เงียบเกิน %v", c.RemoteAddr(), idleTimeout)
					return
				}
			}

			if err != io.EOF {
				log.Printf("อ่านข้อมูลพลาด: %v", err)
			}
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

		go handleconn(conn)
	}
}
