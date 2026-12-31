#!/bin/sh
# Gets a 1 GB Google Cloud e2-micro (Debian) ready for Clearlook, before deploy/install.sh.
#   sudo sh prepare.sh
# Safe to run twice.
set -eu

# 2 GB swap: the app stays small (event store 64 MB, Go 96 MB), swap only absorbs spikes such as
# the weekly backup and the first start's migrations.
if ! swapon --show | grep -q /swapfile; then
  fallocate -l 2G /swapfile
  chmod 600 /swapfile
  mkswap /swapfile
  swapon /swapfile
  grep -q '^/swapfile' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi
# use swap only when RAM is really short, and keep file caches from crowding out the app
cat > /etc/sysctl.d/90-clearlook.conf <<'EOF'
vm.swappiness = 10
vm.vfs_cache_pressure = 150
EOF
sysctl --system >/dev/null

# logs: at most 100 MB on disk, 16 MB in memory
mkdir -p /etc/systemd/journald.conf.d
cat > /etc/systemd/journald.conf.d/90-clearlook.conf <<'EOF'
[Journal]
SystemMaxUse=100M
RuntimeMaxUse=16M
EOF
systemctl restart systemd-journald

# Google's guest agents use ~60 MB; the OS Config agent isn't needed
systemctl disable --now google-osconfig-agent 2>/dev/null || true

# the app's memory: Go's own soft limit 256 MB (GOMEMLIMIT; the event store keeps its own 64 MB);
# slowed (MemoryHigh) before the kernel would kill it. The cgroup also counts the page cache the
# event store reads through, so keep these well above the app's own use (400/450 was too tight)
mkdir -p /etc/systemd/system/platform.service.d
cat > /etc/systemd/system/platform.service.d/90-memory.conf <<'EOF'
[Service]
MemoryHigh=600M
MemoryMax=800M
Environment=GOGC=50
Environment=GOMEMLIMIT=256MiB
EOF
systemctl daemon-reload

# security updates install themselves
DEBIAN_FRONTEND=noninteractive apt-get -qq update
DEBIAN_FRONTEND=noninteractive apt-get -qq install -y unattended-upgrades curl ca-certificates sqlite3 >/dev/null

free -m
df -h /
echo "Ready for deploy/install.sh"
