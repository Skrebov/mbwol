# Native Linux installation

Run the service inside a dedicated Debian VM or unprivileged LXC with systemd
and a bridged network interface on the desktop's LAN. The service needs
to send a local UDP broadcast and receive HTTP and TFTP traffic. Keep these
ports off the public internet. No Docker daemon is required.

Build in the checkout for the target CPU. For an x86-64 Linux guest, including
when building on an Apple Silicon Mac, run

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o mbwol .
```

Copy the binary, the service file and a customized copy of
`mbwol.example.json` named `mbwol.json` into a staging directory on the
guest. Run the following in that directory for a fresh installation.
Keep the JSON free of secrets. The dynamic service user needs read access.

```sh
sudo install -d -m 0755 /etc/mbwol
sudo install -m 0755 mbwol /usr/local/bin/mbwol
sudo install -m 0644 mbwol.json /etc/mbwol/mbwol.json
sudo install -m 0644 mbwol.service /etc/systemd/system/mbwol.service
sudo sh -ec '
  umask 077
  set -C
  token=$(openssl rand -hex 32)
  printf "MBWOL_API_TOKEN=%s\n" "$token" > /etc/mbwol/mbwol.env
'
sudo systemctl daemon-reload
sudo systemctl enable --now mbwol.service
curl -fsS http://127.0.0.1:8000/healthz
```

Store the token from the root-only environment file in the controller's
secret store. The unit requires the environment file. Do not leave its
token empty. HTTP sends this token in cleartext, so restrict the API to a
trusted controller and protect the path with TLS on shared networks.

Check the authenticated endpoint without waking the PC. Substitute your
configured host ID for `desktop`.

```sh
sudo sh -ec '
  . /etc/mbwol/mbwol.env
  printf "Authorization: Bearer %s\n" "$MBWOL_API_TOKEN" |
    curl -fsS -H @- http://127.0.0.1:8000/boot/desktop
'
```

After configuration changes use `sudo systemctl restart mbwol`. Restarts clear
pending choices. Inspect startup failures, packet sends and acknowledgements
with `sudo journalctl -u mbwol -n 50`. Stop automatic startup with
`sudo systemctl disable --now mbwol`. Remove the network check from GRUB
before permanently shutting down the server to avoid network retries.
