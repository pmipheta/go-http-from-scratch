# go-http-from-scratch

An HTTP/1.1 server written from scratch in Go — no `net/http`, just `net` and the standard library primitives.

The goal is to understand what frameworks hide: accepting TCP connections, reading bytes, parsing HTTP requests, and writing responses.

## Status

- [x] Phase 1 — Go basics
- [x] Phase 2 — TCP echo server (goroutine per connection)
- [x] Phase 3 — read timeouts (5s idle timeout)
- [x] Phase 4 — HTTP request parser (request line, headers, query)
- [x] Phase 5 — HTTP response writer (status codes, Content-Length, 400 on bad input)
- [x] Phase 6 — routing (`/`, `/hello`, `/time`, 404, 405)
- [x] Phase 7 — keep-alive (connection reuse, `Connection` header, idle timeout)
- [ ] Phase 8 — graceful shutdown & deploy

## What it does

- Listens on TCP `:8080`
- Accepts connections in an `Accept` loop, one goroutine per connection
- Applies a 5s read deadline to every request
- Parses the HTTP request line: method, path, version
- Parses headers into a lowercase-keyed map
- Parses the query string with `net/url`
- Enforces an 8 KB header limit
- Builds responses through a reusable `writeResponse` helper
- Routes by path: `/` (HTML home), `/hello` (query `name`), `/time` (RFC3339 clock)
- Returns `404 Not Found` for unknown paths, `405 Method Not Allowed` for non-GET requests
- Responds `200 OK`, or `400 Bad Request` on malformed input
- Supports HTTP/1.1 keep-alive: reuses the connection until the client sends `Connection: close`
- Closes idle connections after 5 seconds without a new request

## Run

```bash
go run .
```

## Test

```bash
curl -i "http://localhost:8080/hello?name=bank"
```

Expected:

```
HTTP/1.1 200 OK
Content-Type: text/plain; charset=utf-8
Content-Length: 5
Connection: close

hello
```

## Notes

- `ReadString('\n')` from a `bufio.Reader` returns one line at a time, including the trailing `\r\n` — trim it before parsing.
- A request is a single byte stream: request line, headers, blank line, then optional body.
- Header names are case-insensitive, so they are stored lowercase.
- `strings.Cut` / `strings.SplitN(s, ":", 2)` split only on the first colon, keeping values like `Host: 127.0.0.1:9090` intact.
- The header block is capped at 8 KB to prevent memory abuse.
- `Content-Length` must be the body length in bytes.
