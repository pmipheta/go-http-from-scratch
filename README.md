# go-http-from-scratch

A TCP echo server written from scratch in Go — the first step toward building an HTTP/1.1 server without using `net/http`.

The goal of this project is to understand what frameworks hide: how TCP connections are accepted, how bytes are read and written, and (later) how HTTP requests are parsed and responses are built.

## Status

- [x] Phase 1 — Go basics
- [x] Phase 2 — TCP echo server (goroutine per connection)
- [x] Phase 3 — read timeouts (5s idle timeout)
- [ ] Phase 4 — HTTP request parser
- [ ] Phase 5 — HTTP response writer
- [ ] Phase 6 — routing
- [ ] Phase 7 — keep-alive
- [ ] Phase 8 — graceful shutdown & deploy

## What it does

- Listens on TCP `:8080`
- Accepts connections in an `Accept` loop
- Handles each connection in its own goroutine
- Reads bytes into a 4 KB buffer and writes them back (echo)
- Closes the connection on EOF, read error, or write error

## Run

```bash
go run .
```

## Test (PowerShell)

```powershell
$c = [System.Net.Sockets.TcpClient]::new("localhost", 8080)
$s = $c.GetStream()
$b = [Text.Encoding]::ASCII.GetBytes("hello`n")
$s.Write($b, 0, $b.Length)

$buf = New-Object byte[] 1024
$n = $s.Read($buf, 0, 1024)
[Text.Encoding]::ASCII.GetString($buf, 0, $n)

$c.Close()
```

Expected output: `hello`

## Notes

- `c.Read` may return fewer bytes than the buffer size — TCP is a byte stream, not a message stream.
- The `n > 0` check must come before the `err` check so the last chunk of data is not dropped when a read returns data together with `io.EOF`.
- `defer c.Close()` guarantees the connection and its file descriptor are released when the handler returns.
