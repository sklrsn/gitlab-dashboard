#!/usr/bin/env bash
# Install or upgrade gitlab-dashboard as a systemd service.
# Usage: sudo ./install.sh /path/to/gitlab-dashboard-linux-amd64
set -euo pipefail

BIN_SRC=${1:?usage: sudo $0 <path-to-binary>}
HERE=$(cd "$(dirname "$0")" && pwd)
CONF=/etc/gitlab-dashboard
TOKEN=$CONF/token

[[ $EUID -eq 0 ]] || { echo "run as root (sudo)" >&2; exit 1; }
[[ -x $BIN_SRC ]] || chmod +x "$BIN_SRC"
"$BIN_SRC" version

sd_version=$(systemctl --version | awk 'NR==1 {print $2}')
if (( sd_version < 248 )); then
  echo "systemd $sd_version is too old: the unit needs 248+ for LoadCredential= with %d." >&2
  exit 1
fi

if ! id gitlab-dashboard >/dev/null 2>&1; then
  useradd --system --no-create-home --home-dir /var/lib/gitlab-dashboard --shell /usr/sbin/nologin gitlab-dashboard
fi

install -m 0755 "$BIN_SRC" /usr/local/bin/gitlab-dashboard
install -m 0644 "$HERE/gitlab-dashboard.service" /etc/systemd/system/gitlab-dashboard.service
# Group-writable with the sticky bit: the service can write its block list
# (block.lst) here, but can't delete or replace root's files.
install -d -m 1770 -o root -g gitlab-dashboard "$CONF"
systemctl daemon-reload

first_install=no
if [[ ! -f $CONF/env ]]; then
  install -m 0600 -o root -g root "$HERE/../env.example" "$CONF/env"
  echo "Created $CONF/env from the example."
  first_install=yes
fi

# The token gets its own root-only file; systemd passes it to the service.
if [[ ! -s $TOKEN ]]; then
  if [[ -t 0 ]]; then
    read -rsp "GitLab token (read_api), input hidden: " tok; echo
    [[ -n $tok ]] || { echo "no token entered" >&2; exit 1; }
    (umask 077; printf '%s' "$tok" > "$TOKEN")
    unset tok
    chown root:root "$TOKEN"
    echo "Saved the token to $TOKEN (root only)."
  else
    echo "No token yet. Create it, then start the service:" >&2
    echo "  sudo install -m 600 /dev/stdin $TOKEN <<< 'glpat-…'" >&2
    exit 1
  fi
fi
if grep -Eq '^[[:space:]]*GITLAB_TOKEN=[^[:space:]]' "$CONF/env"; then
  echo "Warning: $CONF/env still sets GITLAB_TOKEN. It's ignored (the token file wins); remove it from the env file." >&2
fi

if [[ $first_install == yes ]]; then
  echo "Edit $CONF/env (GITLAB_URL, DEFAULT_SCOPE, ...), then run: systemctl enable --now gitlab-dashboard"
  exit 0
fi

systemctl enable gitlab-dashboard >/dev/null
systemctl restart gitlab-dashboard
sleep 1
systemctl --no-pager --lines=5 status gitlab-dashboard
