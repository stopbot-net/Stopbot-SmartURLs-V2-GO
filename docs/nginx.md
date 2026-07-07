# Nginx Deployment

Use Nginx as a reverse proxy in front of the SmartURLs Go binary.

Recommended flow:

```text
Visitor -> Nginx -> SmartURLs Go -> STOPBOT API
```

## 1. Configure SmartURLs

Set SmartURLs to listen only on localhost:

```env
SMARTURLS_ADDR=127.0.0.1:8080
SMARTURLS_TRUST_PROXY_HEADERS=true
```

`SMARTURLS_TRUST_PROXY_HEADERS=true` is recommended only when the Go app is not
publicly accessible and all traffic passes through Nginx.

When enabled, SmartURLs reads:

```text
X-Forwarded-For
X-Forwarded-Proto
```

## 2. Run SmartURLs

Example:

```bash
./smarturls
```

Make sure it is reachable locally:

```bash
curl http://127.0.0.1:8080/
```

## 3. Configure Nginx

Example server block:

```nginx
server {
    listen 80;
    server_name your-domain.example;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

If TLS is terminated by Nginx, use your normal HTTPS server block and keep the
same `location /` proxy configuration.

## 4. Test And Reload

```bash
sudo nginx -t
sudo systemctl reload nginx
```

Then test:

```text
https://your-domain.example/swWV8j
```

## Notes

- Do not expose the Go app port publicly if you use proxy headers.
- Keep `Host`, `X-Forwarded-For`, and `X-Forwarded-Proto` headers.
- Use the SmartURLs `keyname` as the path, for example `/swWV8j`.
