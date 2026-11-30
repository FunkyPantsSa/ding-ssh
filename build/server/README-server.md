# ding-ssh browser server

This package runs the browser version of ding-ssh on a Linux host. It stores
its administrator verifier and application data in a dedicated data directory;
it does not use the desktop application's profile or system keyring. Run it as
a dedicated unprivileged service account.

## Initialize and serve

Create a private data directory and an owner-readable password file first:

```sh
# Create the ding-ssh user/group before these commands.
install -d -o ding-ssh -g ding-ssh -m 700 /var/lib/ding-ssh-server
install -o ding-ssh -g ding-ssh -m 600 /dev/null /etc/ding-ssh-admin-password
${EDITOR:-vi} /etc/ding-ssh-admin-password
sudo -u ding-ssh ding-ssh-server admin init \
  --data-dir /var/lib/ding-ssh-server \
  --password-file /etc/ding-ssh-admin-password
```

`admin init` is a one-time operation and never overwrites an existing
administrator verifier. The password file is read only during initialization;
the server does not need it after that. Do not pass the password as a command
line argument.

To set a password interactively, omit `--password-file`; the command prompts
for the password twice without terminal echo. Stop the service before resetting
the password with `ding-ssh-server admin reset --data-dir /var/lib/ding-ssh-server`,
optionally using a new owner-only password file.
Restart the service after the reset. Both commands require the same explicit
`--data-dir` used by the service.

Start on a local address behind a TLS reverse proxy:

```sh
ding-ssh-server serve --model web \
  --host 127.0.0.1 \
  --port 20090 \
  --data-dir /var/lib/ding-ssh-server
```

For a deliberately private LAN deployment, the process can listen directly on
all interfaces (`--host 0.0.0.0 --port 20090`). Put it behind HTTPS and a
firewall when it is reachable beyond a trusted LAN. `--public-origin` must be
set when a reverse proxy presents a different public origin. Direct TLS is also
available with `--tls-cert` and `--tls-key`.

The server administrator login is separate from SSH credentials. The browser
session is an HttpOnly cookie with a CSRF token for state-changing requests;
failed logins are rate limited. Server-side shell access is disabled unless
`--allow-server-terminal` is explicitly supplied.

## systemd

The package includes `ding-ssh-server.service`. Create a `ding-ssh` user and
group, install the binary at `/usr/local/bin/ding-ssh-server`, install the unit
under `/etc/systemd/system/`, then run:

```sh
systemctl daemon-reload
systemctl enable --now ding-ssh-server.service
systemctl status ding-ssh-server.service
```

The unit runs as `ding-ssh`, keeps the private data directory at
`/var/lib/ding-ssh-server`, enables `ProtectSystem=strict`, and does not run as
root. Change the `ExecStart` host or add a reverse-proxy override rather than
running the service with root privileges.

## Build

From the repository root:

```sh
APP_VERSION=0.0.0-dev task build:server
APP_VERSION=0.0.0-dev task package:server
```

The package task emits separate Linux `amd64` and `arm64` archives plus
`SHA256SUMS.txt`. The server CLI requires `--model web --data-dir DIR` when
serving; initialization and reset also require an explicit data directory.
`-h` / `--help` prints Chinese and English usage.
