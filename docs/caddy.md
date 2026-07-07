# Caddy Deployment

Use Caddy as a reverse proxy in front of the SmartURLs Go binary.

Recommended flow:

```text
Visitor -> Caddy -> SmartURLs Go -> STOPBOT API
```

## 1. Configure SmartURLs

```env
SMARTURLS_ADDR=127.0.0.1:8080
SMARTURLS_TRUST_PROXY_HEADERS=true
```

When enabled, SmartURLs reads:

```text
X-Forwarded-For
X-Forwarded-Proto
```

## 2. Run SmartURLs

```bash
./smarturls
```

## 3. Configure Caddy

Example `Caddyfile`:

```caddyfile
your-domain.example {
    reverse_proxy 127.0.0.1:8080
}
```

Caddy automatically forwards common proxy headers such as `X-Forwarded-For` and
`X-Forwarded-Proto`.

## 4. Reload Caddy

```bash
sudo caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

Then test:

```text
https://your-domain.example/swWV8j
```

## Notes

- Do not expose the Go app port publicly if you use proxy headers.
- Use the SmartURLs `keyname` as the path, for example `/swWV8j`.
