# go-http-from-scratch

![CI](https://github.com/pmipheta/go-http-from-scratch/actions/workflows/ci.yml/badge.svg)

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
- [x] Phase 8 — request body, graceful shutdown, Docker & deploy

## Routes

| Method | Path | Response |
|---|---|---|
| GET | `/` | HTML home page |
| GET | `/hello?name=...` | `hello <name>` (default `world`) |
| GET | `/time` | current time (RFC3339) |
| POST | `/echo` | echoes the request body |
| other path | — | `404 Not Found` |
| wrong method | — | `405 Method Not Allowed` |

## Limits

| Limit | Value | Status on violation |
|---|---|---|
| Header block | 8 KB | `431 Request Header Fields Too Large` |
| Request body | 1 MB | `413 Payload Too Large` |
| Idle time between requests | 5 s | connection closed |
| `Transfer-Encoding: chunked` | not supported | `501 Not Implemented` |

## What it does

- Listens on TCP `:8080`
- Accepts connections in an `Accept` loop, one goroutine per connection
- Applies a 5s read deadline to every request
- Parses the HTTP request line: method, path, version
- Parses headers into a lowercase-keyed map
- Parses the query string with `net/url`
- Reads the request body using `Content-Length` (max 1 MB)
- Builds responses through a reusable `writeResponse` helper
- Routes by path and method
- Supports HTTP/1.1 keep-alive: reuses the connection until the client sends `Connection: close`
- Closes idle connections after 5 seconds without a new request
- Shuts down gracefully on Ctrl+C / SIGTERM (stops accepting, waits for in-flight requests)

## Run

```bash
go run .
```

## Test

```bash
# GET
curl -i "http://localhost:8080/hello?name=bank"

# POST body
curl -i -X POST --data "hello body" "http://localhost:8080/echo"

# keep-alive (two requests on one connection)
curl -v --http1.1 "http://localhost:8080/" "http://localhost:8080/time"

# graceful shutdown: press Ctrl+C in the server terminal
```

Expected for `/hello?name=bank`:

```
HTTP/1.1 200 OK
Content-Type: text/plain; charset=utf-8
Content-Length: 11
Connection: keep-alive

hello bank
```

## Testing

```bash
go vet ./...
go test -race ./...
```

Tests cover:

- response writer: status line, headers, `Content-Length`, body, keep-alive
- request parser: request line, query, headers, body, error mapping (400 / 413 / 431 / 501)
- keep-alive decision: HTTP/1.0 vs HTTP/1.1, case-insensitive `Connection` tokens

## Benchmark

Local loopback benchmark (Windows 11, Go 1.27.4, `hey`):

```bash
hey -n 20000 -c 100 http://127.0.0.1:8080/hello?name=bench
```

| Metric | Result |
|---|---|
| Throughput | ~8,300 req/s |
| Average latency | 12 ms |
| Fastest / slowest | 0.1 ms / 52.5 ms |
| Responses | 20,000 × `200 OK` |

Numbers vary by machine. This measures the server on loopback, not a production network.

## Deploy

The production instance is a single Docker container on a Linux VPS, reachable only over Tailscale.

- **Endpoint:** `http://100.79.85.72:15000/`
- **Image:** locally built `go-http-from-scratch` from `main`; distroless, non-root
- **Revision label:** `org.opencontainers.image.revision` records the deployed Git commit
- **Exposure:** bound only to the Tailscale interface, not `0.0.0.0` or the public IP

Pushing to `main` runs [`.github/workflows/deploy.yml`](.github/workflows/deploy.yml):

1. Run `go vet ./...`, `go test -race ./...`, and `go build ./...` on GitHub-hosted Ubuntu.
2. A dedicated self-hosted runner `vps-go-http` on the VPS (labels `self-hosted`, `linux`, `x64`, `go-deploy`) updates `~/go-http-from-scratch` to the main commit and builds the Docker image with the commit SHA as its revision label.
3. Replace the container with:

   ```bash
   docker run -d --name go-http-from-scratch --restart unless-stopped \
     -p 100.79.85.72:15000:8080 go-http-from-scratch
   ```

4. Assert that the image revision equals the triggering commit SHA, then smoke-test `/hello?name=deploy` and `/time` through the Tailscale address.

The service is **not an Internet-facing HTTPS endpoint**. Tailscale encrypts traffic between the tailnet device and the VPS. The workflow did previously open port 15000 with UFW; that step has been removed because a Docker `-p 15000:8080` binding would otherwise bypass UFW and expose the server publicly.

The deploy job polls GitHub outbound from the dedicated runner under `/home/deployer/actions-runner-go`; it needs no inbound SSH from GitHub-hosted runners. Pull-request tests stay on GitHub-hosted runners. The older SSH secrets (`VPS_HOST`, `VPS_USER`, `VPS_SSH_KEY`) are no longer used by this workflow and can be removed from repository settings.

### Run the container locally

```bash
docker build -t go-http-from-scratch .
docker run --rm -p 127.0.0.1:8080:8080 --name http-from-scratch go-http-from-scratch
curl -sS http://127.0.0.1:8080/hello?name=local
```

The final image is small (distroless) and runs as `nonroot`; it contains only the statically built server binary.

## Notes

- `ReadString('\n')` from a `bufio.Reader` returns one line at a time, including the trailing `\r\n` — trim it before parsing.
- A request is a single byte stream: request line, headers, blank line, then optional body.
- Header names are case-insensitive, so they are stored lowercase.
- `strings.Cut` / `strings.SplitN(s, ":", 2)` split only on the first colon, keeping values like `Host: 127.0.0.1:9090` intact.
- `Content-Length` must be the body length in bytes.
- The body must be read completely before parsing the next request on a keep-alive connection — otherwise body bytes are mistaken for a request line.
- Keeping `bufio.Reader` at connection scope (not per request) preserves bytes that were buffered ahead.