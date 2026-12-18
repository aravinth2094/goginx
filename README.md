[![Actions Status](https://github.com/aravinth2094/goginx/workflows/Go%20Build/badge.svg)](https://github.com/aravinth2094/goginx/actions)
[![Go Report Card](https://goreportcard.com/badge/github.com/aravinth2094/goginx)](https://goreportcard.com/report/github.com/aravinth2094/goginx)
# Goginx
A simpler version of Nginx, BUT MORE.

## Features
* Upstreams
* Discovery Server (```POST /discovery { service, host, port }```, optionally protected by a token)
* Custom HTTP Headers
* File Server
* Whitelist (the client IP comes from X-Forwarded-For only when the connection is from a proxy listed in ```trustedProxies```)
* Compression
* CORS
* Secure HTTP Headers
* Remote configuration file
* Timeout
* Cache (GET requests)
* Logging
* Prometheus metrics (```/metrics```)
* Graceful shutdown on SIGINT and SIGTERM

## Installation
Install the latest version with Go:
```shell
go install github.com/aravinth2094/goginx@latest
```

Or build from source (needs Go, make and goreleaser):
```shell
make build
```
```make vet``` and ```make test``` run the checks that CI runs.

## Goginx Configuration
Run using
```shell
goginx -c config.json
```
```shell
goginx -c https://<fileuploadserver.io>/config.json
```
or if you have ```goginx.json``` in the current directory
```shell
goginx
```
Help Menu
```shell
Usage of goginx:
  -V    Validate configuration file
  -c string
        Goginx configuration file location (default "goginx.json")
  -h    Print this help
  -v    Print the version
```
Basic Sample goginx.json file
```json
{
    "routes" : [
        {
            "path" : "/search",
            "forwardUrl" : "https://httpbin.org/anything",
            "allowedMethods": [ "GET", "POST" ]
        }
    ]
}
```

Advanced Sample goginx.json file
```json
{
    "listen" : ":443",
    "certificate" : "cert.pem",
    "key" : "key.pem",
    "log" : "goginx.log",
    "whitelist": [
        "127.0.0.1",
        "192.168.1.0/24"
    ],
    "trustedProxies": [
        "10.0.0.0/8"
    ],
    "compression" : true,
    "upstreams" : {
        "httpbin" : [
            "https://httpbin.org"
        ]
    },
    "discovery" : true,
    "discoveryToken" : "change-me",
    "routes" : [
        {
            "path" : "/search",
            "forwardUrl" : "httpbin:/anything",
            "allowedMethods": [ "GET", "POST" ],
            "forwardIp": true,
            "appendPath": false,
            "customHeaders" : {
                "X-Custom-Header1" : "Custom-Header1-Value",
                "X-Custom-Header2" : "Custom-Header2-Value"
            },
            "secureHeaders" : true,
            "cors" : {
                "origin" : "*",
                "methods" : "GET, POST",
                "credentials": true,
                "maxAge": "86400",
                "allowedHeaders": "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization",
                "cacheControl": "no-cache",
                "vary": "Accept-Encoding"
            },
            "cache" : 60,
            "timeout" : 5000
        },
        {
            "path" : "/downloads",
            "forwardUrl" : "file://dist"
        }
    ]
}
```
## Configuration reference

### Top level
| Field | Description |
|---|---|
| `listen` | Address to listen on. Default `:80`. |
| `certificate`, `key` | TLS certificate and key files. When both are set goginx serves HTTPS. |
| `log` | Access log file. Default `goginx.log`. |
| `whitelist` | IPs or CIDR ranges allowed to connect. Empty allows everyone. Applies to every route, `/metrics` and `/discovery`. |
| `trustedProxies` | Proxy IPs or CIDR ranges whose `X-Forwarded-For` header is trusted as the client IP. Empty trusts none, so the connecting address is used. List your load balancer here if goginx sits behind one. |
| `compression` | Gzip responses. |
| `upstreams` | Named groups of servers. A route with `forwardUrl` `name:/path` load-balances across them round robin. |
| `discovery` | Enables `POST /discovery` and lets routes reach registered services. |
| `discoveryToken` | When set, registrations must send `Authorization: Bearer <token>`. Recommended whenever `discovery` is on. |
| `routes` | The routes, below. |

### Routes
| Field | Description |
|---|---|
| `path` | Path goginx listens on. |
| `forwardUrl` | `https://host/path`, `upstream:/path` (an upstream or discovered service) or `file://dir` (serve files). |
| `allowedMethods` | HTTP methods to forward, in any case. |
| `forwardIp` | Add the client IP to `X-Forwarded-For`. |
| `appendPath` | Add the request path to `forwardUrl`. |
| `customHeaders` | Headers added to the forwarded request. |
| `secureHeaders` | Add common security headers to the response. |
| `cors` | `origin`, `methods`, `credentials`, `maxAge`, `allowedHeaders`, `cacheControl` (sets `Cache-Control`) and `vary` (sets `Vary`). With an `origin` set, goginx answers `OPTIONS` preflight requests itself unless `OPTIONS` is in `allowedMethods`. |
| `cache` | Seconds to cache GET responses (status below 300). The cache key is the URL, so don't cache routes whose responses differ per user or set cookies. |
| `timeout` | Request timeout in milliseconds. |

## Discovery
With `"discovery": true`, a service registers itself with:
```shell
curl -X POST http://goginx/discovery \
  -H 'Authorization: Bearer change-me' \
  -H 'Content-Type: application/json' \
  -d '{"service":"orders","host":"10.0.0.12","port":8080}'
```
A route with `forwardUrl` `orders:/v1` then forwards to `http://10.0.0.12:8080/v1`, round robin across every active registration. goginx checks each registration every 60 seconds and skips ones that don't answer; registering again marks it active. When no registration is active, the route uses the `orders` upstreams if there are any, and answers 503 otherwise.

## Responses from goginx
* 403 when the client is not in the whitelist
* 502 when the upstream can't be reached
* 503 when a discovery route has no active service and no upstreams
