# Apache Deployment

Use Apache as a reverse proxy in front of the SmartURLs Go binary.

Recommended flow:

```text
Visitor -> Apache -> SmartURLs Go -> STOPBOT API
```

## 1. Enable Apache Proxy Modules

On Debian or Ubuntu:

```bash
sudo a2enmod proxy
sudo a2enmod proxy_http
sudo a2enmod headers
sudo systemctl restart apache2
```

## 2. Configure SmartURLs

Set SmartURLs to listen only on localhost:

```env
SMARTURLS_ADDR=127.0.0.1:8080
SMARTURLS_TRUST_PROXY_HEADERS=true
```

`SMARTURLS_TRUST_PROXY_HEADERS=true` is recommended only when the Go app is not
publicly accessible and all traffic passes through Apache.

When enabled, SmartURLs reads:

```text
X-Forwarded-For
X-Forwarded-Proto
```

## 3. Run SmartURLs

```bash
./smarturls
```

Make sure it is reachable locally:

```bash
curl http://127.0.0.1:8080/
```

## 4. Configure Apache VirtualHost

Example HTTP VirtualHost:

```apache
<VirtualHost *:80>
    ServerName your-domain.example

    ProxyPreserveHost On
    ProxyAddHeaders On
    ProxyPass / http://127.0.0.1:8080/
    ProxyPassReverse / http://127.0.0.1:8080/

    RequestHeader set X-Forwarded-Proto "http"
</VirtualHost>
```

For HTTPS, use your normal TLS VirtualHost and set:

```apache
RequestHeader set X-Forwarded-Proto "https"
```

## 5. Test And Reload

```bash
sudo apachectl configtest
sudo systemctl reload apache2
```

Then test:

```text
https://your-domain.example/swWV8j
```

## Notes

- Apache `.htaccess` rewrite rules are not needed for the Go version.
- Apache only needs to proxy the request path to the Go application.
- Keep `ProxyAddHeaders On` enabled so Apache sends `X-Forwarded-For`.
- Use the SmartURLs `keyname` as the path, for example `/swWV8j`.
