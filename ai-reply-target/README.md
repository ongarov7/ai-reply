# AI-Reply campaign redirect

Use `https://get.ai-reply.kz/` for new campaigns. Existing links to `https://target.ai-reply.kz/` use the same Caddy block and redirect directly to the same destinations. The website and API keep their existing routes.

| Visitor | HTTPS 302 destination |
| --- | --- |
| iPhone and iPad | [App Store](https://apps.apple.com/kz/app/ai-reply/id6818570150) |
| Android | [Google Play](https://play.google.com/store/apps/details?id=kz.yerek.aireply) |
| Desktop, unknown device, or known link preview crawler | [AI-Reply](https://ai-reply.kz/) |

Routing uses the User-Agent and the platform client hint when available. An iPad sending an identical macOS request goes to the website. Meta's preview and ads crawlers follow the website redirect to its Open Graph metadata. `GET` and `HEAD` use the same selection, with `Cache-Control: private, no-store, max-age=0`.

## Deploy

1. In the Hoster.kz DNS zone for `ai-reply.kz`, point the `get` A record to `154.59.111.195`. Keep the existing `target` A record at the same IP. Set TTL to 300 seconds or use the provider default. The origin uses IPv4.
2. Install `site.caddy` and `redirect.tmpl` in `/etc/caddy/ai-reply-target/`, readable by Caddy. Add this line outside the existing site block in `/etc/caddy/Caddyfile`.

   ```caddyfile
   import /etc/caddy/ai-reply-target/site.caddy
   ```

3. Validate the merged config with `caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile` and run `systemctl reload caddy`. Caddy obtains and renews the certificate using its existing automatic HTTPS configuration. The origin must accept traffic on ports 80 and 443.
4. Check both hostnames with `dig +short get.ai-reply.kz A` and `dig +short target.ai-reply.kz A`. Run `python3 ai-reply-target/check-redirect.py` and `python3 ai-reply-target/check-redirect.py --url https://target.ai-reply.kz/`. The checks use the prefetch header to keep test clicks out of the campaign log. Check `https://ai-reply.kz/healthz` after the reload. To roll back the new hostname, restore the previous `site.caddy` with `target.ai-reply.kz` only, validate, and reload Caddy.

## Preflight

Run the project on a loopback Caddy listener using the same Caddy version deployed to production. Run these commands from the repository root in a shell with Caddy on `PATH`.

```sh
campaign_dir="$PWD/ai-reply-target"
campaign_tmp=$(mktemp -d)
printf '{\n\tadmin off\n\tdefault_bind 127.0.0.1\n}\nimport %s/site.caddy\n' "$campaign_dir" > "$campaign_tmp/Caddyfile"
CAMPAIGN_ADDRESS='http://get.ai-reply.kz:18081, http://target.ai-reply.kz:18081' \
CAMPAIGN_TEMPLATE_ROOT="$campaign_dir" CAMPAIGN_LOG="$campaign_tmp/clicks.json" \
XDG_CONFIG_HOME="$campaign_tmp/config" XDG_DATA_HOME="$campaign_tmp/data" \
caddy run --config "$campaign_tmp/Caddyfile" --adapter caddyfile
```

In another shell, run the checks for both addresses.

```sh
for host in get.ai-reply.kz target.ai-reply.kz; do
    python3 ai-reply-target/check-redirect.py --url "https://$host:18081/" --origin 127.0.0.1:18081
done
```

## Campaign analytics

Example campaign URL with a source, medium, and campaign name.

```text
https://get.ai-reply.kz/?utm_source=instagram&utm_medium=paid_social&utm_campaign=launch
```

The redirect carries the standard UTM fields shown in `redirect.tmpl`. Caddy writes rotating JSON logs at `/var/log/caddy/ai-reply-target.json`. Read `ts`, `status`, and `resp_headers.Location[0]` for click time, redirect status, destination platform, and campaign parameters. The logs omit client IPs, request headers, and raw URLs. Known previews, HEAD, and prefetch requests are excluded. The metric counts redirect requests and can include repeat visits. Store-install attribution uses the respective app store's campaign reporting.
