# Run SmartURLs With systemd

On Linux servers, run the SmartURLs Go binary as a `systemd` service so it
starts automatically after reboot.

## 1. Suggested Directory Layout

```text
/opt/stopbot-smarturls/
  smarturls
  .env
```

Example:

```bash
sudo mkdir -p /opt/stopbot-smarturls
sudo cp smarturls /opt/stopbot-smarturls/smarturls
sudo cp .env /opt/stopbot-smarturls/.env
sudo chmod +x /opt/stopbot-smarturls/smarturls
```

Keep `.env` private:

```bash
sudo chmod 600 /opt/stopbot-smarturls/.env
```

## 2. Create systemd Service

Create:

```text
/etc/systemd/system/stopbot-smarturls.service
```

Example:

```ini
[Unit]
Description=STOPBOT SmartURLs V2 Go
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/opt/stopbot-smarturls
ExecStart=/opt/stopbot-smarturls/smarturls
Restart=always
RestartSec=3
EnvironmentFile=/opt/stopbot-smarturls/.env

[Install]
WantedBy=multi-user.target
```

## 3. Start The Service

```bash
sudo systemctl daemon-reload
sudo systemctl enable stopbot-smarturls
sudo systemctl start stopbot-smarturls
```

Check status:

```bash
sudo systemctl status stopbot-smarturls
```

View logs:

```bash
sudo journalctl -u stopbot-smarturls -f
```

## Notes

- Use `SMARTURLS_ADDR=127.0.0.1:8080` when running behind Nginx, Apache, Caddy,
  or another reverse proxy.
- `systemd` does not send proxy headers. `SMARTURLS_TRUST_PROXY_HEADERS=true`
  only matters when another reverse proxy is in front of the app.
- Keep `.env` out of public repositories and support screenshots.
