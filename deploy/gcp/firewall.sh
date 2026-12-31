#!/bin/sh
# Ports 80 and 443 only from Cloudflare (the site is proxied); SSH only over Tailscale (security
# PRD B1: no public SSH). Only this table is replaced, so Tailscale's own rules stay.
# Re-run by clearlook-firewall.timer every day so new Cloudflare ranges are picked up.
#   sudo sh firewall.sh
set -eu
v4=$(curl -fsS --max-time 20 https://www.cloudflare.com/ips-v4 | tr '\n' ',' | sed 's/,$//')
v6=$(curl -fsS --max-time 20 https://www.cloudflare.com/ips-v6 | tr '\n' ',' | sed 's/,$//')
# a failed download keeps the rules already loaded rather than locking the site out
[ -n "$v4" ] && [ -n "$v6" ] || { echo "Could not fetch Cloudflare's ranges; rules unchanged." >&2; exit 1; }
cat > /etc/nftables.conf <<RULES
#!/usr/sbin/nft -f
# replace only our table: a full flush would also drop Tailscale's rules
table inet filter
delete table inet filter
table inet filter {
  set cloudflare4 { type ipv4_addr; flags interval; elements = { $v4 } }
  set cloudflare6 { type ipv6_addr; flags interval; elements = { $v6 } }
  chain input {
    type filter hook input priority 0; policy drop;
    ct state established,related accept
    ct state invalid drop
    iif lo accept
    meta l4proto { icmp, ipv6-icmp } accept
    iifname "tailscale0" tcp dport 22 accept
    udp dport 41641 accept
    tcp dport { 80, 443 } ip saddr @cloudflare4 accept
    tcp dport { 80, 443 } ip6 saddr @cloudflare6 accept
  }
  chain forward { type filter hook forward priority 0; policy drop; }
  chain output { type filter hook output priority 0; policy accept; }
}
RULES
nft -c -f /etc/nftables.conf
nft -f /etc/nftables.conf
systemctl enable nftables >/dev/null 2>&1
echo "Firewall: 80/443 from $(echo "$v4,$v6" | tr ',' '\n' | wc -l) Cloudflare ranges, SSH over Tailscale only."
