# Microsoft IIS Deployment

Use Microsoft IIS as a reverse proxy in front of the SmartURLs Go executable.

Recommended flow:

```text
Visitor -> IIS -> SmartURLs Go -> STOPBOT API
```

## 1. Required IIS Components

Install these IIS components:

- IIS
- URL Rewrite
- Application Request Routing, also called ARR

After installing ARR, open IIS Manager and enable proxy support:

1. Open **IIS Manager**.
2. Select the server node.
3. Open **Application Request Routing Cache**.
4. Click **Server Proxy Settings**.
5. Enable **Enable proxy**.
6. Apply the change.

## 2. Configure SmartURLs

Example `.env`:

```env
SMARTURLS_ADDR=127.0.0.1:8080
SMARTURLS_TRUST_PROXY_HEADERS=true
```

`SMARTURLS_TRUST_PROXY_HEADERS=true` is recommended only when the Go app is not
publicly accessible and all traffic passes through IIS.

When enabled, SmartURLs reads:

```text
X-Forwarded-For
X-Forwarded-Proto
```

## 3. Run SmartURLs

On Windows PowerShell:

```powershell
.\smarturls.exe
```

Make sure it is reachable locally:

```powershell
curl.exe http://127.0.0.1:8080/
```

## 4. Add IIS Reverse Proxy Rule

In the IIS site for your SmartURLs domain:

1. Open **URL Rewrite**.
2. Click **Add Rule(s)**.
3. Select **Reverse Proxy**.
4. Enter:

```text
127.0.0.1:8080
```

5. Apply the rule.

This forwards requests like:

```text
https://your-domain.example/swWV8j
```

to:

```text
http://127.0.0.1:8080/swWV8j
```

## 5. Forward The Original Scheme

If IIS receives HTTPS traffic and proxies to `http://127.0.0.1:8080`, configure
IIS to send:

```text
X-Forwarded-Proto: https
```

This helps SmartURLs send the correct public URL to the STOPBOT API.

In IIS URL Rewrite, add this allowed server variable:

```text
HTTP_X_FORWARDED_PROTO
```

Then set it to `https` in the rewrite rule for your HTTPS site.

## 6. Optional web.config Example

If you manage rules with `web.config`, use this as a starting point:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<configuration>
  <system.webServer>
    <rewrite>
      <rules>
        <rule name="SmartURLs Go Reverse Proxy" stopProcessing="true">
          <match url="(.*)" />
          <serverVariables>
            <set name="HTTP_X_FORWARDED_PROTO" value="https" />
          </serverVariables>
          <action type="Rewrite" url="http://127.0.0.1:8080/{R:1}" />
        </rule>
      </rules>
    </rewrite>
  </system.webServer>
</configuration>
```

## Notes

- Keep the Go app listening on `127.0.0.1`, not a public interface.
- Use `SMARTURLS_TRUST_PROXY_HEADERS=true` only after ARR/URL Rewrite is sending
  the forwarded headers.
- Run `smarturls.exe` as a Windows service for production.
- Use the SmartURLs `keyname` as the path, for example `/swWV8j`.
