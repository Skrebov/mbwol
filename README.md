# mbwol

Wake a dual-boot PC from Home Assistant and choose its next OS. This fork of
[bducha/mbwol](https://github.com/bducha/mbwol) keeps boot commands on the PC.
The server sends a Wake-on-LAN packet and serves a small TFTP marker for the
selected OS. GRUB checks for that marker and selects a local menu entry.
Waking a suspended PC resumes its existing OS and bypasses GRUB.

## Migrating from upstream

**Update both the server configuration and GRUB.** Remove the old TFTP
`source` line before switching servers. Replace each `configs` object with an
array of names, for example `["fedora", "windows"]`. The old `/config` endpoint
is gone. The HTTP route uses POST. Compose builds this checkout locally and
requires a bearer token. Existing upstream container images do not contain
these changes.

## Server on the local network

Use a Linux host on the desktop's broadcast network. Reserve the desktop's
wired IP in DHCP and confirm that GRUB obtains this address. Also give the
server a stable address. Allow the HTTP API only from trusted controllers.
Restrict TFTP to the booting machine, including the UDP transfer ports.
TFTP has no authentication. A marker can influence OS selection even though
its contents are never executed. Use an isolated LAN or VLAN. Keep both
services off the public internet. Use HTTPS through a trusted proxy if
the HTTP path is not private.

1. Copy `mbwol.example.json` to `mbwol.json`. Set the desktop IP, Ethernet
   MAC and subnet broadcast address. The host map key is the ID.
2. Set `MBWOL_API_TOKEN` to a long random secret in the shell or a private
   Compose `.env` file. Keep the token out of Git.
3. Run `docker compose up -d --build` on Linux. The container uses host
   networking. It needs TCP 8000 and UDP 69 available.
4. Check `curl -fsS http://127.0.0.1:8000/healthz`. HTTP 200 confirms the
   HTTP handler responds. It does not test the network path to the PC.

For a Debian VM or LXC, see the [systemd installation guide](deploy/README.md).
For a native build run `go build -o mbwol .` with Go 1.24 or newer. Give
the service permission to bind UDP 69. The binary reads `MBWOL_CONFIG_FILE`
(default `mbwol.json`), `MBWOL_HTTP_PORT` (8000), `MBWOL_VERBOSE` (false)
and `MBWOL_API_TOKEN`. An empty token disables authentication in native
mode. Restart after editing the configuration.

## Local GRUB configuration

First verify that Fedora boots unattended by default and that WoL works
after shutdown from each OS. Enable the UEFI network stack if needed.
At the GRUB console test `net_ls_cards` and `net_bootp` with the networking
modules below. Availability depends on firmware and the signed GRUB build.

Use a local GRUB snippet that runs **after** the normal default is set
and before the menu is displayed. For example, on a machine that already
defaults to Fedora, check only the Windows override. Replace the server IP
and placeholder with the actual stable Windows menu ID from your GRUB
configuration. Avoid numeric indices that move after kernel updates.

```grub
insmod net
insmod efinet
insmod tftp
insmod cat
if net_bootp; then
    if cat (tftp,192.168.1.20)/boot/windows; then
        set default='YOUR-WINDOWS-MENU-ID'
    fi
fi
```

With this snippet a Fedora request overwrites a pending Windows choice and
leaves the local default in place. A missing marker can print a TFTP error.
In QEMU with Debian GRUB 2.06, entry selection took about 3 seconds
with a responsive server and 35 seconds when all TFTP requests went
unanswered. GRUB retries independently of the server's selection timeout.
Actual firmware, DHCP and network conditions affect the delay. Test a normal boot,
a Windows request and an unavailable server at the physical console before
relying on remote operation. Keep a working local boot path.

## Requests

```sh
curl -fsS -X POST -H "Authorization: Bearer $MBWOL_API_TOKEN" \
  http://192.168.1.20:8000/boot/desktop/windows
```

Replace `windows` with `fedora` to request the default. HTTP 200 means the
packet was sent locally. It cannot confirm delivery or a successful boot.
Unknown hosts and OS names return 404 without sending a packet.
A failed send returns 500 and restores the previous choice.

- Host and choice names allow letters, digits, underscores and hyphens.
- `broadcastIp` defaults to `255.255.255.255`.
- `timeout` counts seconds from selection. Zero or omitted disables expiry.
  Reads never extend it. Use a finite value longer than firmware startup and DHCP.
- `resetAfterGet: true` clears the matching choice after a successful
  transfer. Failed transfers can retry. A later selection supersedes the
  previous one. Restarting the process clears all choices.

### Inspect a pending selection

`GET /boot/{id}` uses the same bearer token as POST. It sends no wake packet,
consumes no marker and does not extend the expiry.

```sh
curl -fsS -H "Authorization: Bearer $MBWOL_API_TOKEN" \
  http://192.168.1.20:8000/boot/desktop
```

An example response while waiting for GRUB is

```json
{"pending":{"choice":"windows","expiresAt":"2026-12-21T18:02:00Z"}}
```

An unbounded request has `"expiresAt":null`. The response is
`{"pending":null}` when there is no pending choice. This endpoint cannot
tell whether a machine is awake or which OS is running. With the Windows-only
check above, a Fedora request stays pending until it expires or is superseded
because GRUB never asks for a Fedora marker.

### Home Assistant

For Home Assistant, define a secret named `mbwol_authorization` containing
the full value `Bearer YOUR_TOKEN`. Add these actions to `configuration.yaml`,
merging with any existing `rest_command` section.

```yaml
rest_command:
  boot_windows:
    url: "http://192.168.1.20:8000/boot/desktop/windows"
    method: POST
    headers:
      Authorization: !secret mbwol_authorization
  boot_fedora:
    url: "http://192.168.1.20:8000/boot/desktop/fedora"
    method: POST
    headers:
      Authorization: !secret mbwol_authorization
```

## Verification

Run `go test -race ./...` and `go vet ./...`. The tests use loopback
sockets for the magic packet and TFTP transfer. Run `./test.sh` with Docker
on Linux to exercise the HTTP request, magic packet and a standalone GRUB
image under QEMU/OVMF. The test checks the override, the next boot after
acknowledgement, a superseding default request and fallback with the server
stopped. The test uses loopback for the magic packet. It does not test
physical power-on, real OS startup or Fedora's signed GRUB.
